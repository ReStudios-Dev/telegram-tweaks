package tg

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"math"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/message/unpack"
	"github.com/gotd/td/telegram/query"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tgtweaks/internal/domain"
)

const (
	maxChats = 1000
	// Telegram's value for "share until I turn it off".
	periodForever = math.MaxInt32
)

type client struct {
	c      *telegram.Client
	api    *tg.Client
	cancel context.CancelFunc
	done   chan struct{}
}

// storage keeps the session in memory and reports every change.
type storage struct {
	mu   sync.Mutex
	data []byte
	save func([]byte) error
}

func (s *storage) LoadSession(context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.data) == 0 {
		return nil, session.ErrNotFound
	}
	return s.data, nil
}

func (s *storage) StoreSession(_ context.Context, b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = append([]byte(nil), b...)
	return s.save(s.data)
}

func (g *Gateway) Connect(ctx context.Context, data []byte, save func([]byte) error) (domain.Client, error) {
	// The client outlives the request that opened it.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c := g.client(&storage{data: data, save: save}, nil)
	cl := &client{c: c, api: c.API(), cancel: cancel, done: make(chan struct{})}

	ready := make(chan struct{})
	var runErr error
	go func() {
		defer close(cl.done)
		defer cancel()
		runErr = c.Run(runCtx, func(ctx context.Context) error {
			if _, err := c.Self(ctx); err != nil {
				return err
			}
			close(ready)
			<-ctx.Done()
			return ctx.Err()
		})
	}()

	timeout := time.NewTimer(connectTimeout)
	defer timeout.Stop()
	select {
	case <-ready:
		return cl, nil
	case <-cl.done:
		return nil, mapError(runErr)
	case <-timeout.C:
		cancel()
		return nil, domain.NewError("TELEGRAM_TIMEOUT")
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	}
}

func (c *client) Close()                { c.cancel(); <-c.done }
func (c *client) Done() <-chan struct{} { return c.done }

func (c *client) LogOut(ctx context.Context) error {
	_, err := c.c.LogOut(ctx)
	return mapError(err)
}

func (c *client) Chats(ctx context.Context) ([]domain.Chat, bool, error) {
	var out []domain.Chat
	seen := map[string]bool{}
	n := 0
	it := query.GetDialogs(c.api).BatchSize(100).Iter()
	for it.Next(ctx) {
		if n++; n > maxChats {
			return out, true, nil
		}
		e := it.Value()
		var chat domain.Chat
		switch p := e.Peer.(type) {
		case *tg.InputPeerSelf:
			continue // added below with a proper id
		case *tg.InputPeerUser:
			u, ok := e.Entities.User(p.UserID)
			if !ok || u.Deleted || u.Support {
				continue
			}
			chat = userChat(u)
		case *tg.InputPeerChat:
			g, ok := e.Entities.Chat(p.ChatID)
			if !ok || g.Deactivated || g.Left {
				continue
			}
			chat = domain.Chat{
				Peer: domain.Peer{Kind: domain.PeerChat, ID: g.ID}, Kind: domain.ChatGroup,
				Title: g.Title, Members: g.ParticipantsCount, Avatar: chatAvatar(g.Photo),
			}
		case *tg.InputPeerChannel:
			ch, ok := e.Entities.Channel(p.ChannelID)
			// Live locations don't exist in broadcast channels.
			if !ok || ch.Broadcast || ch.Left {
				continue
			}
			chat = domain.Chat{
				Peer: domain.Peer{Kind: domain.PeerChannel, ID: ch.ID, AccessHash: ch.AccessHash}, Kind: domain.ChatGroup,
				Title: ch.Title, Username: ch.Username, Members: ch.ParticipantsCount, Avatar: chatAvatar(ch.Photo),
			}
		default:
			continue
		}
		if k := chat.Peer.Key(); !seen[k] {
			seen[k] = true
			out = append(out, chat)
		}
	}
	if err := it.Err(); err != nil {
		return nil, false, mapError(err)
	}
	self, err := c.c.Self(ctx)
	if err != nil {
		return nil, false, mapError(err)
	}
	me := userChat(self)
	if !seen[me.Peer.Key()] {
		out = append([]domain.Chat{me}, out...)
	}
	return out, false, nil
}

func userChat(u *tg.User) domain.Chat {
	c := domain.Chat{
		Peer: domain.Peer{Kind: domain.PeerUser, ID: u.ID, AccessHash: u.AccessHash, Self: u.Self},
		Kind: domain.ChatUser, Title: userName(u), Username: u.Username, Avatar: userAvatar(u),
	}
	switch {
	case u.Self:
		c.Kind, c.Title, c.Avatar = domain.ChatSelf, "Избранное", nil
	case u.Bot:
		c.Kind = domain.ChatBot
	}
	return c
}

func chatAvatar(p tg.ChatPhotoClass) []byte {
	if v, ok := p.(*tg.ChatPhoto); ok {
		return expand(v.StrippedThumb)
	}
	return nil
}

func inputPeer(p domain.Peer) tg.InputPeerClass {
	switch {
	case p.Self:
		return &tg.InputPeerSelf{}
	case p.Kind == domain.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ID}
	case p.Kind == domain.PeerChannel:
		return &tg.InputPeerChannel{ChannelID: p.ID, AccessHash: p.AccessHash}
	default:
		return &tg.InputPeerUser{UserID: p.ID, AccessHash: p.AccessHash}
	}
}

func geo(p domain.Point) tg.InputGeoPointClass { return &tg.InputGeoPoint{Lat: p.Lat, Long: p.Lng} }

func (c *client) SendLive(ctx context.Context, p domain.Peer, at domain.Point, period time.Duration) (domain.LiveMessage, error) {
	media := &tg.InputMediaGeoLive{GeoPoint: geo(at)}
	sec := int(period / time.Second)
	if sec == 0 {
		sec = periodForever
	}
	media.SetPeriod(sec)

	id, err := unpack.MessageID(c.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
		Peer: inputPeer(p), Media: media, RandomID: randomID(),
	}))
	if err != nil {
		return domain.LiveMessage{}, mapError(err)
	}
	return domain.LiveMessage{ID: id, Date: time.Now()}, nil
}

func randomID() int64 {
	var b [8]byte
	rand.Read(b[:])
	return int64(binary.LittleEndian.Uint64(b[:]))
}

func (c *client) MoveLive(ctx context.Context, p domain.Peer, id int, to domain.Point) error {
	return c.edit(ctx, p, id, &tg.InputMediaGeoLive{GeoPoint: geo(to)})
}

func (c *client) StopLive(ctx context.Context, p domain.Peer, id int, at domain.Point) error {
	return c.edit(ctx, p, id, &tg.InputMediaGeoLive{Stopped: true, GeoPoint: geo(at)})
}

func (c *client) edit(ctx context.Context, p domain.Peer, id int, m *tg.InputMediaGeoLive) error {
	_, err := c.api.MessagesEditMessage(ctx, &tg.MessagesEditMessageRequest{Peer: inputPeer(p), ID: id, Media: m})
	if tgerr.Is(err, "MESSAGE_NOT_MODIFIED") {
		return nil
	}
	return mapError(err)
}

func (c *client) LiveEnded(ctx context.Context, p domain.Peer, id int) (bool, error) {
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: id}}
	var res tg.MessagesMessagesClass
	var err error
	if p.Kind == domain.PeerChannel {
		res, err = c.api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: p.ID, AccessHash: p.AccessHash}, ID: ids,
		})
	} else {
		res, err = c.api.MessagesGetMessages(ctx, ids)
	}
	if err != nil {
		return false, mapError(err)
	}
	mod, ok := res.AsModified()
	if !ok {
		return false, nil
	}
	for _, m := range mod.GetMessages() {
		msg, ok := m.(*tg.Message)
		if !ok || msg.ID != id {
			continue
		}
		live, ok := msg.Media.(*tg.MessageMediaGeoLive)
		if !ok {
			return true, nil
		}
		if live.Period == periodForever {
			return false, nil
		}
		// Stopping a location shortens its period, so one check covers both cases.
		return time.Now().Unix() >= int64(msg.Date)+int64(live.Period), nil
	}
	return true, nil // deleted
}
