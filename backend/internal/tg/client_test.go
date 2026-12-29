package tg

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tgtweaks/internal/domain"
)

// fake answers RPC calls and passes both sides through the real wire encoding.
type fake func(in bin.Encoder) (bin.Encoder, error)

func (f fake) Invoke(_ context.Context, in bin.Encoder, out bin.Decoder) error {
	var b bin.Buffer
	if err := in.Encode(&b); err != nil {
		return err
	}
	res, err := f(in)
	if err != nil {
		return err
	}
	b.Reset()
	if err := res.Encode(&b); err != nil {
		return err
	}
	return out.Decode(&b)
}

var (
	ctx     = context.Background()
	channel = domain.Peer{Kind: domain.PeerChannel, ID: 7, AccessHash: 9}
	at      = domain.Point{Lat: 50.45, Lng: 30.52}
)

func with(f fake) *client { return &client{api: tg.NewClient(f)} }

func TestSendLive(t *testing.T) {
	for period, want := range map[time.Duration]int{time.Hour: 3600, 0: math.MaxInt32} {
		c := with(func(in bin.Encoder) (bin.Encoder, error) {
			r := in.(*tg.MessagesSendMediaRequest)
			m := r.Media.(*tg.InputMediaGeoLive)
			if got, _ := m.GetPeriod(); got != want {
				t.Errorf("period %d, want %d", got, want)
			}
			if p := m.GeoPoint.(*tg.InputGeoPoint); p.Lat != at.Lat || p.Long != at.Lng {
				t.Errorf("point %v", p)
			}
			if p := r.Peer.(*tg.InputPeerChannel); p.ChannelID != 7 || p.AccessHash != 9 || r.RandomID == 0 {
				t.Errorf("request %v", r)
			}
			return &tg.Updates{Updates: []tg.UpdateClass{
				&tg.UpdateMessageID{ID: 42, RandomID: r.RandomID},
				&tg.UpdateNewChannelMessage{Message: &tg.Message{ID: 42, PeerID: &tg.PeerChannel{ChannelID: 7}}},
			}}, nil
		})
		if m, err := c.SendLive(ctx, channel, at, period); err != nil || m.ID != 42 {
			t.Fatal(m, err)
		}
	}
}

func TestMoveAndStop(t *testing.T) {
	var last *tg.InputMediaGeoLive
	var fail error
	c := with(func(in bin.Encoder) (bin.Encoder, error) {
		last = in.(*tg.MessagesEditMessageRequest).Media.(*tg.InputMediaGeoLive)
		return &tg.Updates{}, fail
	})
	if err := c.MoveLive(ctx, channel, 1, at); err != nil || last.Stopped {
		t.Fatal(last, err)
	}
	if err := c.StopLive(ctx, channel, 1, at); err != nil || !last.Stopped {
		t.Fatal(last, err)
	}
	fail = tgerr.New(400, "MESSAGE_NOT_MODIFIED")
	if err := c.MoveLive(ctx, channel, 1, at); err != nil {
		t.Fatal("an unchanged point is not an error:", err)
	}
	fail = tgerr.New(400, "MESSAGE_ID_INVALID")
	if err := c.MoveLive(ctx, channel, 1, at); !domain.IsCode(err, domain.CodeShareEnded) {
		t.Fatal(err)
	}
	fail = tgerr.New(420, "FLOOD_WAIT_17")
	if err := c.MoveLive(ctx, channel, 1, at); domain.AsError(err).RetryAfter != 17*time.Second {
		t.Fatal(err)
	}
}

func TestLiveEnded(t *testing.T) {
	now := int(time.Now().Unix())
	geo := &tg.GeoPoint{}
	live := func(date, period int) tg.MessageClass {
		m := &tg.Message{ID: 1, Date: date, PeerID: &tg.PeerUser{UserID: 5}}
		m.SetMedia(&tg.MessageMediaGeoLive{Geo: geo, Period: period})
		return m
	}
	for name, tc := range map[string]struct {
		msg  tg.MessageClass
		want bool
	}{
		"running": {live(now-60, 900), false},
		"forever": {live(now-1e6, math.MaxInt32), false},
		"stopped": {live(now-60, 30), true},
		"deleted": {&tg.MessageEmpty{ID: 1}, true},
	} {
		c := with(func(bin.Encoder) (bin.Encoder, error) {
			return &tg.MessagesMessages{Messages: []tg.MessageClass{tc.msg}}, nil
		})
		if got, err := c.LiveEnded(ctx, domain.Peer{Kind: domain.PeerUser, ID: 5}, 1); err != nil || got != tc.want {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}
