package domain

import (
	"context"
	"time"
)

// Gateway is the only door to Telegram. Implementations: tg (MTProto) and demo.
type Gateway interface {
	LoginPhone(ctx context.Context, phone string, p Prompter) (LoginResult, error)
	LoginQR(ctx context.Context, p Prompter) (LoginResult, error)
	// Connect opens a client from a stored session. save is called when keys change.
	Connect(ctx context.Context, session []byte, save func([]byte) error) (Client, error)
}

type LoginResult struct {
	Profile Profile
	Session []byte
}

type CodeChannel int

const (
	CodeApp CodeChannel = iota + 1
	CodeSMS
	CodeCall
	CodeEmail
)

// Prompter asks the human during login. prev is the error of the previous attempt.
type Prompter interface {
	Code(ctx context.Context, ch CodeChannel, length int, prev error) (string, error)
	Password(ctx context.Context, hint string, prev error) (string, error)
	ShowQR(ctx context.Context, url string, expires time.Time) error
}

// Birthday is zero when unknown; Year is zero when hidden.
type Birthday struct{ Day, Month, Year int }

type MediaKind int

const (
	MediaVoice MediaKind = iota + 1
	MediaRound
)

// Media is a file already converted to what Telegram expects.
type Media struct {
	Kind      MediaKind
	Path      string // OGG/Opus for voice, square MP4 for round video
	ThumbPath string // JPEG, round video only
	Duration  time.Duration
	Side      int    // round video only
	Waveform  []byte // voice only: levels 0–31
}

type RemoteMedia struct {
	ID         int64
	AccessHash int64
	Reference  []byte
}

type LiveMessage struct {
	ID   int
	Date time.Time
}

// Client is one authorized Telegram account.
type Client interface {
	Chats(ctx context.Context) (chats []Chat, truncated bool, err error)
	// SendLive: period 0 means "until stopped".
	SendLive(ctx context.Context, p Peer, at Point, period time.Duration) (LiveMessage, error)
	MoveLive(ctx context.Context, p Peer, messageID int, to Point) error
	StopLive(ctx context.Context, p Peer, messageID int, at Point) error
	// LiveEnded reports whether the message was deleted or stopped elsewhere.
	LiveEnded(ctx context.Context, p Peer, messageID int) (bool, error)
	// UploadMedia stores a file in Telegram once; SendMedia then delivers it to any chat.
	UploadMedia(ctx context.Context, m Media) (RemoteMedia, error)
	SendMedia(ctx context.Context, p Peer, m RemoteMedia) error
	Contacts(ctx context.Context) ([]Chat, error)
	// Members lists people of a group; partial is set when Telegram hides some of them.
	Members(ctx context.Context, group Peer) (people []Chat, partial bool, err error)
	Birthday(ctx context.Context, user Peer) (Birthday, error)
	LogOut(ctx context.Context) error
	Close()
	Done() <-chan struct{}
}
