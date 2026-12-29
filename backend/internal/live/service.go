// Package live implements the "Live location" service.
package live

import (
	"context"
	"crypto/rand"
	"sync"
	"time"

	"tgtweaks/internal/account"
	"tgtweaks/internal/domain"
	"tgtweaks/internal/fanout"
	"tgtweaks/internal/store"
)

const (
	minPeriod = time.Minute
	maxPeriod = 24 * time.Hour
)

// Result is the outcome for one chat; a batch may succeed partially.
type Result struct {
	ChatID string
	Share  domain.Share
	Err    error
}

type Service struct {
	accounts *account.Manager
	store    *store.Store
	publish  func(domain.Share)

	mu    sync.Mutex
	locks map[int64]*sync.Mutex
}

func New(a *account.Manager, st *store.Store, publish func(domain.Share)) *Service {
	return &Service{accounts: a, store: st, publish: publish, locks: map[int64]*sync.Mutex{}}
}

// lock serializes changes of one account: a double click or a second tab can't
// create two locations in the same chat, and moves apply in order.
func (s *Service) lock(id int64) func() {
	s.mu.Lock()
	l := s.locks[id]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[id] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// List returns active shares after checking whether any was ended in Telegram itself.
func (s *Service) List(ctx context.Context, acc int64) ([]domain.Share, error) {
	defer s.lock(acc)()
	shares, err := s.store.ActiveShares(ctx, acc)
	if err != nil || len(shares) == 0 {
		return shares, err
	}
	c, err := s.accounts.Client(ctx, acc)
	if err != nil {
		return nil, err
	}
	res := fanout.Each(shares, func(x domain.Share) Result {
		// A failed check is not a proof: keep the share and let the next action decide.
		if ended, err := c.LiveEnded(ctx, x.Peer, x.MessageID); err == nil && ended {
			x.Ended = true
			err = s.store.SaveShare(ctx, x)
			return Result{Share: x, Err: err}
		}
		return Result{Share: x}
	})
	out := shares[:0]
	for _, r := range res {
		if r.Err != nil {
			return nil, r.Err
		}
		if !r.Share.Ended {
			out = append(out, r.Share)
		}
	}
	return out, nil
}

func (s *Service) Start(ctx context.Context, acc int64, chatIDs []string, at domain.Point, period time.Duration) ([]Result, error) {
	if err := at.Validate(); err != nil {
		return nil, err
	}
	if period != 0 && (period < minPeriod || period > maxPeriod) {
		return nil, domain.NewError("BAD_PERIOD")
	}
	chatIDs, err := fanout.Targets(chatIDs)
	if err != nil {
		return nil, err
	}
	defer s.lock(acc)()
	c, err := s.accounts.Client(ctx, acc)
	if err != nil {
		return nil, err
	}
	active, err := s.store.ActiveShares(ctx, acc)
	if err != nil {
		return nil, err
	}
	busy := map[string]bool{}
	for _, x := range active {
		busy[x.Peer.Key()] = true
	}
	return fanout.Each(chatIDs, func(id string) Result {
		if busy[id] {
			return Result{ChatID: id, Err: domain.NewError("ALREADY_LIVE")}
		}
		chat, err := s.accounts.Chat(ctx, acc, id)
		if err != nil {
			return Result{ChatID: id, Err: err}
		}
		msg, err := c.SendLive(ctx, chat.Peer, at, period)
		if err != nil {
			return Result{ChatID: id, Err: err}
		}
		x := domain.Share{
			ID: rand.Text(), AccountID: acc, Peer: chat.Peer, ChatTitle: chat.Title,
			MessageID: msg.ID, Point: at, StartedAt: msg.Date, UpdatedAt: msg.Date,
		}
		if period != 0 {
			x.ExpiresAt = msg.Date.Add(period)
		}
		return s.commit(ctx, x)
	}), nil
}

func (s *Service) Move(ctx context.Context, acc int64, shareIDs []string, to domain.Point) ([]Result, error) {
	if err := to.Validate(); err != nil {
		return nil, err
	}
	return s.change(ctx, acc, shareIDs, func(c domain.Client, x *domain.Share) error {
		if err := c.MoveLive(ctx, x.Peer, x.MessageID, to); err != nil {
			return err
		}
		x.Point, x.UpdatedAt = to, time.Now()
		return nil
	})
}

func (s *Service) Stop(ctx context.Context, acc int64, shareIDs []string) ([]Result, error) {
	return s.change(ctx, acc, shareIDs, func(c domain.Client, x *domain.Share) error {
		err := c.StopLive(ctx, x.Peer, x.MessageID, x.Point)
		if err != nil && !domain.IsCode(err, domain.CodeShareEnded) {
			return err
		}
		x.Ended = true // already gone counts as stopped
		return nil
	})
}

// StopAll is used before logging out: nobody could control the locations afterwards.
func (s *Service) StopAll(ctx context.Context, acc int64) error {
	shares, err := s.store.ActiveShares(ctx, acc)
	if err != nil {
		return err
	}
	for len(shares) > 0 {
		n := min(len(shares), fanout.MaxTargets)
		ids := make([]string, n)
		for i, x := range shares[:n] {
			ids[i] = x.ID
		}
		shares = shares[n:]
		res, err := s.Stop(ctx, acc, ids)
		if err != nil {
			return err
		}
		for _, r := range res {
			if r.Err != nil {
				return r.Err
			}
		}
	}
	return nil
}

func (s *Service) change(ctx context.Context, acc int64, ids []string, fn func(domain.Client, *domain.Share) error) ([]Result, error) {
	ids, err := fanout.Targets(ids)
	if err != nil {
		return nil, err
	}
	defer s.lock(acc)()
	// Loading through the account's own list doubles as the access check.
	active, err := s.store.ActiveShares(ctx, acc)
	if err != nil {
		return nil, err
	}
	byID := map[string]domain.Share{}
	for _, x := range active {
		byID[x.ID] = x
	}
	c, err := s.accounts.Client(ctx, acc)
	if err != nil {
		return nil, err
	}
	return fanout.Each(ids, func(id string) Result {
		x, ok := byID[id]
		if !ok {
			return Result{Err: domain.NewError(domain.CodeShareEnded)}
		}
		if err := fn(c, &x); err != nil {
			if domain.IsCode(err, domain.CodeShareEnded) {
				x.Ended = true
				s.commit(ctx, x)
			}
			return Result{ChatID: x.Peer.Key(), Err: err}
		}
		return s.commit(ctx, x)
	}), nil
}

// commit records what already happened in Telegram, so it ignores cancellation.
func (s *Service) commit(ctx context.Context, x domain.Share) Result {
	if err := s.store.SaveShare(context.WithoutCancel(ctx), x); err != nil {
		return Result{ChatID: x.Peer.Key(), Err: err}
	}
	s.publish(x)
	return Result{ChatID: x.Peer.Key(), Share: x}
}
