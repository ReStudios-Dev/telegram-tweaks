package tg

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tgtweaks/internal/domain"
)

func TestUploadOnceThenSend(t *testing.T) {
	dir := t.TempDir()
	path, thumb := filepath.Join(dir, "f"), filepath.Join(dir, "t.jpg")
	os.WriteFile(path, bytes.Repeat([]byte{1}, 3000), 0o600)
	os.WriteFile(thumb, []byte("jpeg"), 0o600)

	for _, m := range []domain.Media{
		{Kind: domain.MediaVoice, Path: path, Duration: 2500 * time.Millisecond, Waveform: bytes.Repeat([]byte{31}, 100)},
		{Kind: domain.MediaRound, Path: path, ThumbPath: thumb, Duration: 4 * time.Second, Side: 384},
	} {
		var sendErr error
		c := with(func(in bin.Encoder) (bin.Encoder, error) {
			switch r := in.(type) {
			case *tg.UploadSaveFilePartRequest:
				return &tg.BoolTrue{}, nil
			case *tg.MessagesUploadMediaRequest:
				d := r.Media.(*tg.InputMediaUploadedDocument)
				switch a := d.Attributes[0].(type) {
				case *tg.DocumentAttributeAudio:
					if m.Kind != domain.MediaVoice || !a.Voice || a.Duration != 3 || len(a.Waveform) != 63 || d.MimeType != "audio/ogg" {
						t.Errorf("voice: %+v %s", a, d.MimeType)
					}
				case *tg.DocumentAttributeVideo:
					if m.Kind != domain.MediaRound || !a.RoundMessage || a.W != 384 || a.H != 384 || d.Thumb == nil || d.MimeType != "video/mp4" {
						t.Errorf("round: %+v", d)
					}
				}
				res := &tg.MessageMediaDocument{}
				res.SetDocument(&tg.Document{ID: 5, AccessHash: 6, FileReference: []byte{7}, MimeType: d.MimeType})
				return res, nil
			case *tg.MessagesSendMediaRequest:
				id := r.Media.(*tg.InputMediaDocument).ID.(*tg.InputDocument)
				if id.ID != 5 || id.AccessHash != 6 || !bytes.Equal(id.FileReference, []byte{7}) || r.RandomID == 0 {
					t.Errorf("send: %+v", r)
				}
				return &tg.Updates{}, sendErr
			}
			t.Fatalf("unexpected %T", in)
			return nil, nil
		})
		remote, err := c.UploadMedia(ctx, m)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.SendMedia(ctx, channel, remote); err != nil {
			t.Fatal(err)
		}
		for _, rpc := range []string{"VOICE_MESSAGES_FORBIDDEN", "CHAT_SEND_ROUNDVIDEOS_FORBIDDEN", "CHAT_SEND_VOICES_FORBIDDEN"} {
			sendErr = tgerr.New(400, rpc)
			if err := c.SendMedia(ctx, channel, remote); !domain.IsCode(err, "MEDIA_FORBIDDEN") {
				t.Fatal(rpc, err)
			}
		}
	}
}

func TestPackWaveform(t *testing.T) {
	// 1, 2, 3 in five bits each, least significant bit first.
	if got := packWaveform([]byte{1, 2, 3}); !bytes.Equal(got, []byte{0b01000001, 0b00001100}) {
		t.Fatalf("%08b", got)
	}
}
