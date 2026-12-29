// Package media implements the "Voice and round messages" service: any audio
// file becomes a voice message, any video becomes a round one.
package media

import (
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"tgtweaks/internal/account"
	"tgtweaks/internal/domain"
	"tgtweaks/internal/fanout"
)

const (
	MaxUpload      = 300 << 20
	ttl            = 30 * time.Minute
	perAccount     = 3 // older files are dropped
	convertTimeout = 5 * time.Minute
)

type Item struct {
	domain.Media
	ID        string
	Truncated bool

	account int64
	dir     string
	created time.Time

	mu     sync.Mutex // one upload even if two sends arrive together
	remote *domain.RemoteMedia
}

type Result struct {
	ChatID string
	Err    error
}

// Service keeps converted files on disk only until they are sent or expire.
type Service struct {
	accounts *account.Manager
	root     string
	slots    chan struct{} // ffmpeg is heavy: two conversions at a time

	mu    sync.Mutex
	items []*Item // oldest first
}

func New(a *account.Manager) (*Service, error) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			slog.Warn("voice and round messages will not work", "err", err)
		}
	}
	root, err := os.MkdirTemp("", "tgtweaks-media-") // mode 0700
	if err != nil {
		return nil, err
	}
	return &Service{accounts: a, root: root, slots: make(chan struct{}, 2)}, nil
}

func (s *Service) Close() error { return os.RemoveAll(s.root) }

// Prepare saves and converts an uploaded file.
func (s *Service) Prepare(ctx context.Context, acc int64, body io.Reader) (*Item, error) {
	return s.create(ctx, acc, func(path string) error { return save(path, body) }, nil)
}

// Generate converts a file that generate produces at the given path. It is
// heavy work, so it shares the conversion slots.
func (s *Service) Generate(ctx context.Context, acc int64, generate func(ctx context.Context, path string) error) (*Item, error) {
	return s.create(ctx, acc, nil, generate)
}

func (s *Service) create(ctx context.Context, acc int64, receive func(string) error, generate func(context.Context, string) error) (_ *Item, err error) {
	it := &Item{ID: rand.Text(), account: acc}
	it.dir = filepath.Join(s.root, it.ID)
	if err := os.Mkdir(it.dir, 0o700); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(it.dir)
		}
	}()
	src := filepath.Join(it.dir, "source")
	if receive != nil {
		if err := receive(src); err != nil {
			return nil, err
		}
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, convertTimeout)
	defer cancel()
	if generate != nil {
		if err := generate(ctx, src); err != nil {
			return nil, err
		}
	}
	if it.Media, it.Truncated, err = convert(ctx, src, it.dir); err != nil {
		return nil, err
	}
	if err := os.Remove(src); err != nil {
		return nil, err
	}
	it.created = time.Now()

	s.mu.Lock()
	s.items = append(s.items, it)
	s.mu.Unlock()
	n := 0
	s.drop(func(x *Item) bool {
		if x.account == acc {
			n++
		}
		return x.account == acc && n > perAccount
	})
	return it, nil
}

func save(path string, body io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n == 0 {
		err = domain.NewError("BAD_MEDIA")
	}
	return err
}

// Get returns a converted file only to the account that uploaded it.
func (s *Service) Get(acc int64, id string) (*Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.items {
		if x.ID == id && x.account == acc {
			return x, nil
		}
	}
	return nil, domain.NewError("MEDIA_EXPIRED")
}

func (s *Service) Send(ctx context.Context, acc int64, id string, chatIDs []string) ([]Result, error) {
	chatIDs, err := fanout.Targets(chatIDs)
	if err != nil {
		return nil, err
	}
	it, err := s.Get(acc, id)
	if err != nil {
		return nil, err
	}
	c, err := s.accounts.Client(ctx, acc)
	if err != nil {
		return nil, err
	}
	remote, err := it.upload(ctx, c)
	if err != nil {
		return nil, err
	}
	return fanout.Each(chatIDs, func(id string) Result {
		chat, err := s.accounts.Chat(ctx, acc, id)
		if err == nil {
			err = c.SendMedia(ctx, chat.Peer, remote)
		}
		return Result{ChatID: id, Err: err}
	}), nil
}

func (it *Item) upload(ctx context.Context, c domain.Client) (domain.RemoteMedia, error) {
	it.mu.Lock()
	defer it.mu.Unlock()
	if it.remote == nil {
		r, err := c.UploadMedia(ctx, it.Media)
		if err != nil {
			return r, err
		}
		it.remote = &r
	}
	return *it.remote, nil
}

// Purge forgets everything an account has uploaded.
func (s *Service) Purge(acc int64) { s.drop(func(x *Item) bool { return x.account == acc }) }

// drop walks from the newest item to the oldest.
func (s *Service) drop(match func(*Item) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keep := make([]bool, len(s.items))
	for i := len(s.items) - 1; i >= 0; i-- {
		keep[i] = !match(s.items[i])
	}
	left := make([]*Item, 0, len(s.items))
	for i, x := range s.items {
		if keep[i] {
			left = append(left, x)
		} else if err := os.RemoveAll(x.dir); err != nil {
			slog.Warn("remove media", "err", err)
		}
	}
	s.items = left
}

func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			old := time.Now().Add(-ttl)
			s.drop(func(x *Item) bool { return x.created.Before(old) })
		case <-ctx.Done():
			return
		}
	}
}
