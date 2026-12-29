package tg

import (
	"context"
	"errors"
	"math"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"

	"tgtweaks/internal/domain"
)

func (c *client) UploadMedia(ctx context.Context, m domain.Media) (domain.RemoteMedia, error) {
	var none domain.RemoteMedia
	up := uploader.NewUploader(c.api).WithThreads(4)
	file, err := up.FromPath(ctx, m.Path)
	if err != nil {
		return none, mapError(err)
	}
	doc := &tg.InputMediaUploadedDocument{File: file}
	switch m.Kind {
	case domain.MediaVoice:
		a := &tg.DocumentAttributeAudio{Voice: true, Duration: int(math.Ceil(m.Duration.Seconds()))}
		a.SetWaveform(packWaveform(m.Waveform))
		doc.MimeType = "audio/ogg"
		doc.Attributes = []tg.DocumentAttributeClass{a}
	case domain.MediaRound:
		doc.MimeType = "video/mp4"
		doc.Attributes = []tg.DocumentAttributeClass{&tg.DocumentAttributeVideo{
			RoundMessage: true, SupportsStreaming: true, Duration: m.Duration.Seconds(), W: m.Side, H: m.Side,
		}}
		thumb, err := up.FromPath(ctx, m.ThumbPath)
		if err != nil {
			return none, mapError(err)
		}
		doc.SetThumb(thumb)
	}
	// uploadMedia registers the file without sending it anywhere, so a batch
	// of chats needs a single upload.
	res, err := c.api.MessagesUploadMedia(ctx, &tg.MessagesUploadMediaRequest{Peer: &tg.InputPeerSelf{}, Media: doc})
	if err != nil {
		return none, mapError(err)
	}
	media, ok := res.(*tg.MessageMediaDocument)
	if !ok {
		return none, errors.New("uploadMedia did not return a document")
	}
	d, ok := media.Document.(*tg.Document)
	if !ok {
		return none, errors.New("uploadMedia returned an empty document")
	}
	return domain.RemoteMedia{ID: d.ID, AccessHash: d.AccessHash, Reference: d.FileReference}, nil
}

func (c *client) SendMedia(ctx context.Context, p domain.Peer, m domain.RemoteMedia) error {
	_, err := c.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
		Peer: inputPeer(p), RandomID: randomID(),
		Media: &tg.InputMediaDocument{ID: &tg.InputDocument{ID: m.ID, AccessHash: m.AccessHash, FileReference: m.Reference}},
	})
	return mapError(err)
}

// packWaveform writes 5-bit levels back to back, least significant bit first.
func packWaveform(levels []byte) []byte {
	out := make([]byte, (len(levels)*5+7)/8)
	for i, v := range levels {
		bit := i * 5
		w := uint16(v&31) << (bit % 8)
		out[bit/8] |= byte(w)
		if hi := byte(w >> 8); hi != 0 {
			out[bit/8+1] |= hi
		}
	}
	return out
}
