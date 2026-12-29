package transport

import (
	"errors"
	"net/http"
	"time"

	"google.golang.org/protobuf/proto"

	"tgtweaks/internal/domain"
	"tgtweaks/internal/media"
	"tgtweaks/internal/pb"
	"tgtweaks/internal/store"
)

func (s *Server) uploadMedia(w http.ResponseWriter, r *http.Request) {
	if !s.originAllowed(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	id, err := s.account(r)
	if err != nil {
		mediaError(w, err)
		return
	}
	it, err := s.media.Prepare(r.Context(), id, http.MaxBytesReader(w, r.Body, media.MaxUpload))
	if err != nil {
		if r.Context().Err() == nil { // otherwise the user pressed Cancel
			mediaError(w, err)
		}
		return
	}
	writeProto(w, http.StatusOK, mediaInfo(it))
}

func mediaInfo(it *media.Item) *pb.MediaInfo {
	return &pb.MediaInfo{
		Id: it.ID, Kind: pb.MediaInfo_Kind(it.Kind), DurationSec: uint32(it.Duration.Round(time.Second) / time.Second),
		Truncated: it.Truncated, Waveform: it.Waveform,
	}
}

func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	id, err := s.account(r)
	if err != nil {
		mediaError(w, err)
		return
	}
	it, err := s.media.Get(id, r.PathValue("id"))
	if err != nil {
		mediaError(w, err)
		return
	}
	mime := map[domain.MediaKind]string{domain.MediaVoice: "audio/ogg", domain.MediaRound: "video/mp4"}
	w.Header().Set("Content-Type", mime[it.Kind])
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeFile(w, r, it.Path)
}

func mediaError(w http.ResponseWriter, err error) {
	var big *http.MaxBytesError
	status := http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, store.ErrNotFound):
		status, err = http.StatusUnauthorized, domain.NewError("SIGN_IN_REQUIRED")
	case errors.As(err, &big):
		status, err = http.StatusRequestEntityTooLarge, domain.NewError("FILE_TOO_BIG")
	case domain.IsCode(err, "MEDIA_EXPIRED"):
		status = http.StatusNotFound
	case domain.AsError(err).Code == "INTERNAL":
		status = http.StatusInternalServerError
	}
	writeProto(w, status, toError(err))
}

func writeProto(w http.ResponseWriter, status int, m proto.Message) {
	b, err := proto.Marshal(m)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(status)
	w.Write(b)
}
