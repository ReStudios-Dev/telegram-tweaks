package birthdays

import (
	"context"
	"sync"
	"testing"
	"time"

	"tgtweaks/internal/account"
	"tgtweaks/internal/domain"
	"tgtweaks/internal/store"
)

type gateway struct {
	domain.Gateway
	client *client
}

func (g gateway) Connect(context.Context, []byte, func([]byte) error) (domain.Client, error) {
	return g.client, nil
}

type client struct {
	domain.Client
	people []domain.Chat

	mu     sync.Mutex
	calls  int
	answer func(call int, id int64) (domain.Birthday, error)
}

func (c *client) Done() <-chan struct{}                           { return nil }
func (c *client) Contacts(context.Context) ([]domain.Chat, error) { return c.people, nil }
func (c *client) Birthday(_ context.Context, p domain.Peer) (domain.Birthday, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.answer(c.calls, p.ID)
}

func setup(t *testing.T, n int, answer func(int, int64) (domain.Birthday, error)) (*Service, *client, chan Update) {
	t.Helper()
	st, err := store.Open(":memory:", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.SaveAccount(t.Context(), domain.Profile{UserID: 1}, []byte("x")); err != nil {
		t.Fatal(err)
	}
	c := &client{answer: answer}
	for i := range n {
		c.people = append(c.people, domain.Chat{Peer: domain.Peer{Kind: domain.PeerUser, ID: int64(i + 1)}})
	}
	events := make(chan Update, 1000)
	return New(t.Context(), account.NewManager(gateway{client: c}, st), st, 0, func(_ int64, u Update) { events <- u }), c, events
}

// finish collects events until the scan ends.
func finish(t *testing.T, events chan Update) (last Update, people int, paused bool) {
	t.Helper()
	for {
		select {
		case u := <-events:
			people += len(u.People)
			paused = paused || !u.PausedUntil.IsZero()
			if !u.Running {
				return u, people, paused
			}
		case <-time.After(5 * time.Second):
			t.Fatal("scan did not finish")
		}
	}
}

func everyOther(_ int, id int64) (domain.Birthday, error) {
	if id%2 == 0 {
		return domain.Birthday{}, nil
	}
	return domain.Birthday{Day: 1, Month: 2, Year: 2000}, nil
}

func TestScanThenCache(t *testing.T) {
	s, c, events := setup(t, 10, everyOther)
	if u, err := s.Start(t.Context(), 1, Contacts); err != nil || !u.Running || u.Total != 10 {
		t.Fatal(u, err)
	}
	u, people, _ := finish(t, events)
	if people != 5 || u.Checked != 10 || u.More || u.Err != nil {
		t.Fatal(people, u)
	}
	// The second time nothing is asked again, and the snapshot has everyone.
	u, err := s.Start(t.Context(), 1, Contacts)
	if err != nil || u.Running || len(u.People) != 5 || u.Checked != 10 || c.calls != 10 {
		t.Fatal(u, err, c.calls)
	}
}

func TestBigListIsSplitIntoRuns(t *testing.T) {
	s, _, events := setup(t, perRun+20, everyOther)
	s.Start(t.Context(), 1, Contacts)
	if u, _, _ := finish(t, events); u.Checked != perRun || !u.More {
		t.Fatal(u)
	}
	s.Start(t.Context(), 1, Contacts)
	if u, _, _ := finish(t, events); u.Checked != perRun+20 || u.More {
		t.Fatal(u)
	}
}

func TestFloodWait(t *testing.T) {
	flood := func(d time.Duration) func(int, int64) (domain.Birthday, error) {
		return func(call int, id int64) (domain.Birthday, error) {
			if call == 2 {
				return domain.Birthday{}, &domain.Error{Code: "FLOOD_WAIT", RetryAfter: d}
			}
			return everyOther(call, id)
		}
	}
	s, c, events := setup(t, 4, flood(0))
	s.Start(t.Context(), 1, Contacts)
	if u, people, paused := finish(t, events); !paused || u.Err != nil || u.Checked != 4 || people != 2 || c.calls != 5 {
		t.Fatal("a short limit must be waited out:", u, people, paused, c.calls)
	}
	s, _, events = setup(t, 4, flood(time.Hour))
	s.Start(t.Context(), 1, Contacts)
	if u, people, _ := finish(t, events); !domain.IsCode(u.Err, "FLOOD_WAIT") || !u.More || people != 1 {
		t.Fatal("a long limit must end the scan and keep the result:", u, people)
	}
}

func TestStop(t *testing.T) {
	s, _, events := setup(t, 50, everyOther)
	s.pace = 20 * time.Millisecond
	s.Start(t.Context(), 1, Contacts)
	s.Stop(1)
	if u, _, _ := finish(t, events); u.Err != nil || !u.More {
		t.Fatal(u)
	}
}
