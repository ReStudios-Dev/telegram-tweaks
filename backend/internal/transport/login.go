package transport

import (
	"context"
	"errors"
	"sync"
	"time"

	"tgtweaks/internal/domain"
	"tgtweaks/internal/pb"
)

type step int

const (
	stepCode step = iota + 1
	stepPassword
)

type answer struct {
	step step
	text string
}

// loginSlot holds the single login attempt a connection may have.
type loginSlot struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	answers chan answer
	waiting step
}

// begin replaces a running attempt, if any.
func (l *loginSlot) begin(cancel context.CancelFunc) chan answer {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
	l.cancel, l.answers, l.waiting = cancel, make(chan answer, 1), 0
	return l.answers
}

func (l *loginSlot) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
	}
	l.cancel, l.answers, l.waiting = nil, nil, 0
}

func (l *loginSlot) expect(ch chan answer, s step) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.answers == ch {
		l.waiting = s
	}
}

// submit accepts exactly one answer per prompt.
func (l *loginSlot) submit(s step, text string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.answers == nil || l.waiting != s {
		return domain.NewError("WRONG_STEP")
	}
	l.waiting = 0
	l.answers <- answer{s, text}
	return nil
}

type loginFunc func(context.Context, domain.Prompter) (domain.LoginResult, error)

func (c *conn) startLogin(run loginFunc) error {
	if wait, ok := c.s.logins.allow(c.ip); !ok {
		return &domain.Error{Code: "FLOOD_WAIT", RetryAfter: wait}
	}
	ctx, cancel := context.WithTimeout(c.s.ctx, loginTimeout)
	p := &prompter{c: c, answers: c.login.begin(cancel)}
	go func() {
		defer cancel()
		res, err := run(ctx, p)
		if err == nil {
			err = c.s.accounts.SaveLogin(ctx, res)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return // cancelled or replaced: the client has already moved on
		}
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				err = domain.NewError("LOGIN_TIMEOUT")
			}
			c.pushAuth(&pb.AuthState{State: &pb.AuthState_Anonymous{Anonymous: &pb.Anonymous{}}, Error: c.toError(err)})
			return
		}
		c.pushAuth(&pb.AuthState{State: &pb.AuthState_Ticket{Ticket: &pb.SessionTicket{Ticket: c.s.issue(res.Profile.UserID)}}})
	}()
	return nil
}

// prompter bridges the blocking login flow and the browser.
type prompter struct {
	c       *conn
	answers chan answer
}

func (p *prompter) ask(ctx context.Context, s step, st *pb.AuthState, prev error) (string, error) {
	if prev != nil {
		st.Error = p.c.toError(prev)
	}
	p.c.login.expect(p.answers, s)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	p.c.pushAuth(st)
	select {
	case a := <-p.answers:
		return a.text, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (p *prompter) Code(ctx context.Context, ch domain.CodeChannel, length int, prev error) (string, error) {
	return p.ask(ctx, stepCode, &pb.AuthState{State: &pb.AuthState_WaitCode{
		WaitCode: &pb.WaitCode{Channel: pb.WaitCode_Channel(ch), Length: uint32(length)},
	}}, prev)
}

func (p *prompter) Password(ctx context.Context, hint string, prev error) (string, error) {
	return p.ask(ctx, stepPassword, &pb.AuthState{State: &pb.AuthState_WaitPassword{WaitPassword: &pb.WaitPassword{Hint: hint}}}, prev)
}

func (p *prompter) ShowQR(ctx context.Context, url string, expires time.Time) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	p.c.pushAuth(&pb.AuthState{State: &pb.AuthState_WaitQr{WaitQr: &pb.WaitQr{Url: url, ExpiresAt: expires.Unix()}}})
	return nil
}
