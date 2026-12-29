//go:build telegram

// Talks to Telegram's public TEST servers:
//
//	go test -tags telegram ./internal/tg
//
// Since 2026 Telegram no longer creates accounts for random 99966X numbers, so
// the full live-location scenario needs a registered one in TG_TEST_PHONE.
package tg

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/dcs"

	"tgtweaks/internal/domain"
)

const testDC = 2

type testPrompter struct{ t *testing.T }

func (p testPrompter) Code(_ context.Context, _ domain.CodeChannel, n int, prev error) (string, error) {
	if prev != nil {
		return "", prev
	}
	return strings.Repeat(fmt.Sprint(testDC), max(n, 5)), nil
}
func (testPrompter) Password(context.Context, string, error) (string, error) {
	return "", domain.NewError("TEST_NUMBER_HAS_PASSWORD")
}
func (p testPrompter) ShowQR(_ context.Context, url string, _ time.Time) error {
	if !strings.HasPrefix(url, "tg://login?token=") {
		p.t.Errorf("unexpected QR url %q", url)
	}
	return errShown
}

var errShown = domain.NewError("SHOWN")

func testGateway() *Gateway {
	return &Gateway{appID: telegram.TestAppID, appHash: telegram.TestAppHash, dcList: dcs.Test(), dc: testDC, signUp: true}
}

func TestQRToken(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if _, err := testGateway().LoginQR(ctx, testPrompter{t}); !domain.IsCode(err, "SHOWN") {
		t.Fatal(err)
	}
}

// Proves the phone flow reaches the code check and that a wrong code is recognised.
func TestWrongCode(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	phone := fmt.Sprintf("99966%d%04d", testDC, rand.IntN(10000))
	if _, err := testGateway().LoginPhone(ctx, phone, testPrompter{t}); !domain.IsCode(err, "BAD_CODE") {
		t.Fatal(err)
	}
}

func TestLiveLocation(t *testing.T) {
	phone := os.Getenv("TG_TEST_PHONE")
	if phone == "" {
		t.Skip("TG_TEST_PHONE is not set")
	}
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	g := testGateway()
	res, err := g.LoginPhone(ctx, phone, testPrompter{t})
	if err != nil {
		t.Fatal("login:", err)
	}
	c, err := g.Connect(ctx, res.Session, func([]byte) error { return nil })
	if err != nil {
		t.Fatal("connect:", err)
	}
	defer c.Close()
	chats, _, err := c.Chats(ctx)
	if err != nil {
		t.Fatal("chats:", err)
	}
	var self domain.Peer
	for _, x := range chats {
		if x.Kind == domain.ChatSelf {
			self = x.Peer
		}
	}
	for _, period := range []time.Duration{15 * time.Minute, 0} {
		m, err := c.SendLive(ctx, self, domain.Point{Lat: 50.45, Lng: 30.52}, period)
		if err != nil {
			t.Fatal("send:", period, err)
		}
		check := func(want bool) {
			t.Helper()
			if got, err := c.LiveEnded(ctx, self, m.ID); err != nil || got != want {
				t.Fatalf("period %v: ended=%v err=%v, want %v", period, got, err, want)
			}
		}
		check(false)
		to := domain.Point{Lat: 50.46, Lng: 30.53}
		if err := c.MoveLive(ctx, self, m.ID, to); err != nil {
			t.Fatal("move:", err)
		}
		if err := c.MoveLive(ctx, self, m.ID, to); err != nil {
			t.Fatal("same point again:", err)
		}
		check(false)
		if err := c.StopLive(ctx, self, m.ID, to); err != nil {
			t.Fatal("stop:", err)
		}
		time.Sleep(time.Second)
		check(true)
	}
	if err := c.LogOut(ctx); err != nil {
		t.Fatal("logout:", err)
	}
}
