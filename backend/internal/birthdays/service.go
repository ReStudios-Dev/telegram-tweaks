// Package birthdays implements the "Birthdays" service. Telegram gives a
// birthday only with a full profile, one person per request, so looking through
// a group is a slow background scan with a cache.
package birthdays

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"tgtweaks/internal/account"
	"tgtweaks/internal/domain"
	"tgtweaks/internal/store"
)

const (
	Contacts = "contacts" // source; anything else is a chat id

	perRun       = 500 // requests per scan, then the user decides whether to go on
	cacheFor     = 7 * 24 * time.Hour
	longestPause = 2 * time.Minute // a longer flood wait ends the scan
	publishEvery = time.Second
)

type Found struct {
	Person   domain.Chat
	Birthday domain.Birthday
}

// Update describes a scan. People holds everything found so far in a snapshot
// and only the new ones in an event; Seq orders the rest of the fields.
type Update struct {
	ScanID      string
	Seq         uint32
	Source      string
	Total       int
	Checked     int
	Running     bool
	More        bool // some people are still unchecked
	Truncated   bool // the group is bigger than Telegram lets us list
	PausedUntil time.Time
	People      []Found
	Err         error
}

type Service struct {
	accounts *account.Manager
	store    *store.Store
	publish  func(account int64, u Update)
	pace     time.Duration
	ctx      context.Context // scans outlive requests but not the server

	mu    sync.Mutex
	scans map[int64]*scan
}

type scan struct {
	cancel context.CancelFunc

	mu    sync.Mutex
	state Update  // People is the full list
	fresh []Found // found since the last event
}

func New(ctx context.Context, a *account.Manager, st *store.Store, pace time.Duration, publish func(int64, Update)) *Service {
	return &Service{ctx: ctx, accounts: a, store: st, pace: pace, publish: publish, scans: map[int64]*scan{}}
}

// Start begins a scan or joins the same one if it is already running.
func (s *Service) Start(ctx context.Context, acc int64, source string) (Update, error) {
	s.mu.Lock()
	cur := s.scans[acc]
	s.mu.Unlock()
	if cur != nil {
		if u := cur.snapshot(); u.Running && u.Source == source {
			return u, nil
		}
		cur.cancel()
	}

	c, err := s.accounts.Client(ctx, acc)
	if err != nil {
		return Update{}, err
	}
	var people []domain.Chat
	var truncated bool
	if source == Contacts {
		people, err = c.Contacts(ctx)
	} else {
		var chat domain.Chat
		if chat, err = s.accounts.Chat(ctx, acc, source); err != nil {
			return Update{}, err
		}
		if chat.Kind != domain.ChatGroup {
			return Update{}, domain.NewError("NOT_A_GROUP")
		}
		people, truncated, err = c.Members(ctx, chat.Peer)
	}
	if err != nil {
		return Update{}, err
	}
	known, err := s.store.Birthdays(ctx, acc, time.Now().Add(-cacheFor))
	if err != nil {
		return Update{}, err
	}

	runCtx, cancel := context.WithCancel(s.ctx)
	sc := &scan{cancel: cancel, state: Update{ScanID: rand.Text(), Source: source, Total: len(people), Truncated: truncated}}
	var todo []domain.Chat
	for _, p := range people {
		b, ok := known[p.Peer.ID]
		if !ok {
			todo = append(todo, p)
			continue
		}
		sc.state.Checked++
		if b.Month != 0 {
			sc.state.People = append(sc.state.People, Found{p, b})
		}
	}
	if len(todo) > perRun {
		todo = todo[:perRun]
	}
	sc.state.Running = len(todo) > 0

	s.mu.Lock()
	if old := s.scans[acc]; old != nil {
		old.cancel()
	}
	s.scans[acc] = sc
	s.mu.Unlock()

	u := sc.snapshot()
	if len(todo) > 0 {
		go s.run(runCtx, acc, sc, todo)
	} else {
		cancel()
	}
	return u, nil
}

// Stop ends the running scan; what was found stays.
func (s *Service) Stop(acc int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc := s.scans[acc]; sc != nil {
		sc.cancel()
	}
}

// Purge stops the scan and forgets it. The cache goes away with the account.
func (s *Service) Purge(acc int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc := s.scans[acc]; sc != nil {
		sc.cancel()
		delete(s.scans, acc)
	}
}

func (s *Service) run(ctx context.Context, acc int64, sc *scan, todo []domain.Chat) {
	defer sc.cancel()
	err := s.scan(ctx, acc, sc, todo)
	if errors.Is(err, context.Canceled) {
		err = nil // stopped by the user or replaced
	}
	s.publish(acc, sc.change(func(u *Update) {
		u.Running, u.PausedUntil, u.Err = false, time.Time{}, err
		u.More = u.Checked < u.Total
	}))
}

func (s *Service) scan(ctx context.Context, acc int64, sc *scan, todo []domain.Chat) error {
	last := time.Now()
	failed := 0
	for i, p := range todo {
		if i > 0 {
			if err := sleep(ctx, s.pace); err != nil {
				return err
			}
		}
		b, err := s.lookup(ctx, acc, sc, p.Peer)
		switch {
		case err == nil:
			failed = 0
			if err := s.store.SaveBirthday(ctx, acc, p.Peer.ID, b); err != nil {
				return err
			}
		case ctx.Err() != nil:
			return ctx.Err()
		case domain.IsCode(err, "FLOOD_WAIT"), domain.IsCode(err, domain.CodeUnauthorized):
			return err
		default:
			// One odd profile is not a reason to give up, a row of them is.
			if failed++; failed == 3 {
				return err
			}
			continue // stays unchecked, so the next run tries again
		}
		sc.mu.Lock()
		sc.state.Checked++
		if b.Month != 0 {
			f := Found{p, b}
			sc.state.People = append(sc.state.People, f)
			sc.fresh = append(sc.fresh, f)
		}
		sc.mu.Unlock()
		if time.Since(last) >= publishEvery {
			last = time.Now()
			s.publish(acc, sc.change(func(*Update) {}))
		}
	}
	return nil
}

// lookup waits out short flood limits.
func (s *Service) lookup(ctx context.Context, acc int64, sc *scan, p domain.Peer) (domain.Birthday, error) {
	for {
		// Asking every time keeps the client from being closed as idle.
		c, err := s.accounts.Client(ctx, acc)
		if err != nil {
			return domain.Birthday{}, err
		}
		reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		b, err := c.Birthday(reqCtx, p)
		cancel()
		if err == nil || !domain.IsCode(err, "FLOOD_WAIT") {
			return b, err
		}
		wait := domain.AsError(err).RetryAfter + time.Second
		if wait > longestPause {
			return b, err
		}
		s.publish(acc, sc.change(func(u *Update) { u.PausedUntil = time.Now().Add(wait) }))
		if err := sleep(ctx, wait); err != nil {
			return b, err
		}
		s.publish(acc, sc.change(func(u *Update) { u.PausedUntil = time.Time{} }))
	}
}

func (sc *scan) snapshot() Update {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	u := sc.state
	u.People = slices.Clone(u.People)
	return u
}

// change edits the state and returns an event with only the new people.
func (sc *scan) change(fn func(*Update)) Update {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	fn(&sc.state)
	sc.state.Seq++
	u := sc.state
	u.People, sc.fresh = sc.fresh, nil
	return u
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
