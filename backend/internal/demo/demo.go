// Package demo is an in-memory stand-in for Telegram: the whole product can be
// tried (and tested) without api_id and without touching a real account.
package demo

import (
	"context"
	"strings"
	"sync"
	"time"

	"tgtweaks/internal/domain"
)

const (
	Code     = "12345"
	Password = "demo"
)

type Gateway struct{ Latency time.Duration }

var me = domain.Profile{UserID: 1, Name: "Демо-аккаунт", Username: "demo"}

func (g *Gateway) pause(ctx context.Context) error {
	select {
	case <-time.After(g.Latency):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// LoginPhone: code 12345; numbers ending in 2 also ask for the 2FA password.
func (g *Gateway) LoginPhone(ctx context.Context, phone string, p domain.Prompter) (domain.LoginResult, error) {
	if err := g.pause(ctx); err != nil {
		return domain.LoginResult{}, err
	}
	var prev error
	for {
		code, err := p.Code(ctx, domain.CodeApp, len(Code), prev)
		if err != nil {
			return domain.LoginResult{}, err
		}
		if err := g.pause(ctx); err != nil {
			return domain.LoginResult{}, err
		}
		if code == Code {
			break
		}
		prev = domain.NewError("BAD_CODE")
	}
	prev = nil
	for strings.HasSuffix(phone, "2") {
		pw, err := p.Password(ctx, "demo", prev)
		if err != nil {
			return domain.LoginResult{}, err
		}
		if pw == Password {
			break
		}
		prev = domain.NewError("BAD_PASSWORD")
	}
	return domain.LoginResult{Profile: me, Session: []byte("demo")}, nil
}

func (g *Gateway) LoginQR(ctx context.Context, p domain.Prompter) (domain.LoginResult, error) {
	// Nobody can scan a demo code, so it signs in by itself after a while.
	if err := p.ShowQR(ctx, "https://example.com/tgtweaks-demo", time.Now().Add(30*time.Second)); err != nil {
		return domain.LoginResult{}, err
	}
	select {
	case <-time.After(6 * time.Second):
		return domain.LoginResult{Profile: me, Session: []byte("demo")}, nil
	case <-ctx.Done():
		return domain.LoginResult{}, ctx.Err()
	}
}

func (g *Gateway) Connect(context.Context, []byte, func([]byte) error) (domain.Client, error) {
	return &client{g: g, done: make(chan struct{}), live: map[int]bool{}}, nil
}

type client struct {
	g    *Gateway
	once sync.Once
	done chan struct{}

	mu   sync.Mutex
	next int
	live map[int]bool
}

func user(id int64, title, username string) domain.Chat {
	return domain.Chat{Peer: domain.Peer{Kind: domain.PeerUser, ID: id}, Kind: domain.ChatUser, Title: title, Username: username}
}

func group(id int64, title string, members int) domain.Chat {
	return domain.Chat{Peer: domain.Peer{Kind: domain.PeerChannel, ID: id}, Kind: domain.ChatGroup, Title: title, Members: members}
}

// ReadOnlyChat always refuses, to show how a partial failure looks.
const ReadOnlyChat = 207

func (c *client) Chats(ctx context.Context) ([]domain.Chat, bool, error) {
	if err := c.g.pause(ctx); err != nil {
		return nil, false, err
	}
	return []domain.Chat{
		{Peer: domain.Peer{Kind: domain.PeerUser, ID: 1, Self: true}, Kind: domain.ChatSelf, Title: "Избранное"},
		user(101, "Марина Ковальчук", "marina_k"),
		group(201, "Поход на выходные", 8),
		user(102, "Илья Гордеев", "gordeev"),
		group(202, "Семья", 5),
		user(103, "Настя", ""),
		{Peer: domain.Peer{Kind: domain.PeerUser, ID: 104}, Kind: domain.ChatBot, Title: "Погода", Username: "weather_demo_bot"},
		user(105, "Тарас Бондаренко", "taras_b"),
		group(203, "Футбол по четвергам", 23),
		user(106, "Леся", "lesia"),
		user(107, "Денис из автосервиса", ""),
		group(ReadOnlyChat, "Объявления дома (только чтение)", 146),
		user(108, "Ольга Петровна, соседка снизу с третьего этажа", ""),
		user(109, "Курьер Антон", "anton_delivery"),
	}, false, nil
}

func (c *client) SendLive(ctx context.Context, p domain.Peer, _ domain.Point, _ time.Duration) (domain.LiveMessage, error) {
	if err := c.g.pause(ctx); err != nil {
		return domain.LiveMessage{}, err
	}
	if p.ID == ReadOnlyChat {
		return domain.LiveMessage{}, domain.NewError("CHAT_FORBIDDEN")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	c.live[c.next] = true
	return domain.LiveMessage{ID: c.next, Date: time.Now()}, nil
}

func (c *client) MoveLive(ctx context.Context, _ domain.Peer, _ int, _ domain.Point) error {
	return c.g.pause(ctx)
}

func (c *client) StopLive(ctx context.Context, _ domain.Peer, id int, _ domain.Point) error {
	c.mu.Lock()
	delete(c.live, id)
	c.mu.Unlock()
	return c.g.pause(ctx)
}

// LiveEnded: a fresh demo client knows nothing about older messages, so never claims an end.
func (c *client) LiveEnded(context.Context, domain.Peer, int) (bool, error) { return false, nil }
func (c *client) UploadMedia(ctx context.Context, _ domain.Media) (domain.RemoteMedia, error) {
	return domain.RemoteMedia{ID: 1}, c.g.pause(ctx)
}

func (c *client) SendMedia(ctx context.Context, p domain.Peer, _ domain.RemoteMedia) error {
	if p.ID == ReadOnlyChat {
		return domain.NewError("CHAT_FORBIDDEN")
	}
	return c.g.pause(ctx)
}

func (c *client) Contacts(ctx context.Context) ([]domain.Chat, error) {
	chats, _, err := c.Chats(ctx)
	var out []domain.Chat
	for _, x := range chats {
		if x.Kind == domain.ChatUser {
			out = append(out, x)
		}
	}
	return out, err
}

var names = []string{"Андрей", "Оксана", "Богдан", "Ирина", "Виктор", "Юля", "Максим", "Соня", "Роман", "Катя", "Павел", "Алина"}

func (c *client) Members(ctx context.Context, p domain.Peer) ([]domain.Chat, bool, error) {
	if p.ID == ReadOnlyChat {
		return nil, false, domain.NewError("MEMBERS_HIDDEN")
	}
	chats, _, err := c.Chats(ctx)
	var out []domain.Chat
	for _, g := range chats {
		for i := range g.Members {
			if g.Peer.ID == p.ID {
				out = append(out, user(p.ID*100+int64(i), names[i%len(names)]+" "+string("АБВГДЕЖЗ"[i%8*2:i%8*2+2])+".", ""))
			}
		}
	}
	return out, false, err
}

func (c *client) Birthday(ctx context.Context, p domain.Peer) (domain.Birthday, error) {
	select {
	case <-time.After(c.g.Latency / 4):
	case <-ctx.Done():
		return domain.Birthday{}, ctx.Err()
	}
	now, n := time.Now(), int(p.ID)
	switch {
	case p.ID == 106:
		return domain.Birthday{Day: now.Day(), Month: int(now.Month()), Year: now.Year() - 30}, nil
	case n%6 == 0:
		return domain.Birthday{}, nil // hidden
	case n%5 == 0:
		return domain.Birthday{Day: n%28 + 1, Month: n%12 + 1}, nil
	}
	return domain.Birthday{Day: n*7%28 + 1, Month: n*5%12 + 1, Year: 1975 + n*13%34}, nil
}

func (c *client) LogOut(context.Context) error { return nil }
func (c *client) Close()                       { c.once.Do(func() { close(c.done) }) }
func (c *client) Done() <-chan struct{}        { return c.done }
