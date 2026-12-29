// Package domain holds types shared by every layer. It depends on nothing.
package domain

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
)

type PeerKind string

const (
	PeerUser    PeerKind = "u"
	PeerChat    PeerKind = "c"
	PeerChannel PeerKind = "s"
)

// Peer is everything needed to address a Telegram chat after a restart.
type Peer struct {
	Kind       PeerKind
	ID         int64
	AccessHash int64
	Self       bool
}

// Key is unique per account: user, chat and channel ids overlap in Telegram.
func (p Peer) Key() string { return string(p.Kind) + strconv.FormatInt(p.ID, 10) }

type ChatKind int

const (
	ChatUser ChatKind = iota + 1
	ChatBot
	ChatGroup
	ChatSelf
)

type Chat struct {
	Peer     Peer
	Kind     ChatKind
	Title    string
	Username string
	Members  int
	Avatar   []byte
}

type Profile struct {
	UserID   int64
	Name     string
	Username string
	Avatar   []byte
}

type Point struct{ Lat, Lng float64 }

func (p Point) Validate() error {
	// Negated comparisons also reject NaN.
	if !(math.Abs(p.Lat) <= 90) || !(math.Abs(p.Lng) <= 180) {
		return NewError("BAD_POINT")
	}
	return nil
}

type Share struct {
	ID        string
	AccountID int64
	Peer      Peer
	ChatTitle string
	MessageID int
	Point     Point
	StartedAt time.Time
	UpdatedAt time.Time
	ExpiresAt time.Time // zero means "until stopped"
	Ended     bool
}

func (s Share) Active(now time.Time) bool {
	return !s.Ended && (s.ExpiresAt.IsZero() || now.Before(s.ExpiresAt))
}

// Error carries a stable code that is safe to show to the client.
type Error struct {
	Code       string
	RetryAfter time.Duration
	Cause      error
}

func NewError(code string) *Error { return &Error{Code: code} }

func (e *Error) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Code, e.Cause)
	}
	return e.Code
}
func (e *Error) Unwrap() error { return e.Cause }

// AsError converts any error to a client-safe one; unknown errors become INTERNAL.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Code: "INTERNAL", Cause: err}
}

func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

const (
	CodeUnauthorized = "UNAUTHORIZED" // Telegram session was revoked
	CodeShareEnded   = "SHARE_ENDED"  // the live message is gone or finished
)
