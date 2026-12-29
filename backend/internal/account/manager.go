// Package account owns the lifecycle of connected Telegram clients: one per
// account, opened on demand and shared by every browser tab and service.
package account

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"tgtweaks/internal/domain"
	"tgtweaks/internal/store"
)

const (
	idleAfter = 10 * time.Minute
	chatsTTL  = 5 * time.Minute
)

type Manager struct {
	gw    domain.Gateway
	store *store.Store

	mu       sync.Mutex
	accounts map[int64]*account
}

type account struct {
	mu        sync.Mutex // held while connecting or loading chats, so work is never doubled
	client    domain.Client
	lastUsed  time.Time
	chats     []domain.Chat
	truncated bool
	chatsAt   time.Time
}

func NewManager(gw domain.Gateway, st *store.Store) *Manager {
	return &Manager{gw: gw, store: st, accounts: map[int64]*account{}}
}

func (m *Manager) Gateway() domain.Gateway { return m.gw }

func (m *Manager) get(id int64) *account {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.accounts[id]
	if a == nil {
		a = &account{}
		m.accounts[id] = a
	}
	return a
}

// Client returns a live client, connecting if needed.
func (m *Manager) Client(ctx context.Context, id int64) (domain.Client, error) {
	a := m.get(id)
	a.mu.Lock()
	defer a.mu.Unlock()
	return m.clientLocked(ctx, id, a)
}

func (m *Manager) clientLocked(ctx context.Context, id int64, a *account) (domain.Client, error) {
	a.lastUsed = time.Now()
	if a.client != nil {
		select {
		case <-a.client.Done():
			a.client = nil // died; reconnect below
		default:
			return a.client, nil
		}
	}
	data, err := m.store.TelegramSession(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, domain.NewError(domain.CodeUnauthorized)
	}
	if err != nil {
		return nil, err
	}
	c, err := m.gw.Connect(ctx, data, func(b []byte) error {
		return m.store.UpdateTelegramSession(context.Background(), id, b)
	})
	if err != nil {
		return nil, err
	}
	a.client = c
	return c, nil
}

func (m *Manager) Chats(ctx context.Context, id int64, refresh bool) ([]domain.Chat, bool, error) {
	a := m.get(id)
	a.mu.Lock()
	defer a.mu.Unlock()
	if !refresh && a.chats != nil && time.Since(a.chatsAt) < chatsTTL {
		return a.chats, a.truncated, nil
	}
	c, err := m.clientLocked(ctx, id, a)
	if err != nil {
		return nil, false, err
	}
	chats, truncated, err := c.Chats(ctx)
	if err != nil {
		return nil, false, err
	}
	a.chats, a.truncated, a.chatsAt = chats, truncated, time.Now()
	return chats, truncated, nil
}

// Chat resolves a client-supplied id. Only chats from the account's own list resolve.
func (m *Manager) Chat(ctx context.Context, id int64, key string) (domain.Chat, error) {
	a := m.get(id)
	a.mu.Lock()
	chats := a.chats
	a.mu.Unlock()
	if chats == nil {
		var err error
		if chats, _, err = m.Chats(ctx, id, false); err != nil {
			return domain.Chat{}, err
		}
	}
	for _, c := range chats {
		if c.Peer.Key() == key {
			return c, nil
		}
	}
	return domain.Chat{}, domain.NewError("CHAT_UNAVAILABLE")
}

// SaveLogin stores a fresh login and retires the session it replaces.
func (m *Manager) SaveLogin(ctx context.Context, r domain.LoginResult) error {
	id := r.Profile.UserID
	a := m.get(id)
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, err := m.store.Profile(ctx, id); err == nil {
		// Otherwise an orphaned device would stay in Telegram's session list.
		if old, err := m.clientLocked(ctx, id, a); err == nil {
			if err := old.LogOut(ctx); err != nil {
				slog.Warn("retire previous telegram session", "err", err)
			}
			old.Close()
		}
		a.client = nil
	}
	a.chats = nil
	return m.store.SaveAccount(ctx, r.Profile, r.Session)
}

// Remove closes the client and deletes everything stored about the account.
func (m *Manager) Remove(ctx context.Context, id int64, logOut bool) error {
	a := m.get(id)
	a.mu.Lock()
	defer a.mu.Unlock()
	if logOut {
		if c, err := m.clientLocked(ctx, id, a); err == nil {
			if err := c.LogOut(ctx); err != nil {
				slog.Warn("telegram log out", "err", err)
			}
		}
	}
	if a.client != nil {
		a.client.Close()
	}
	a.client, a.chats = nil, nil
	return m.store.DeleteAccount(ctx, id)
}

// Run closes idle clients until ctx is done, then closes all of them.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			m.closeIdle(time.Now().Add(-idleAfter))
		case <-ctx.Done():
			m.closeIdle(time.Now().Add(time.Hour))
			return
		}
	}
}

func (m *Manager) closeIdle(before time.Time) {
	m.mu.Lock()
	all := make([]*account, 0, len(m.accounts))
	for _, a := range m.accounts {
		all = append(all, a)
	}
	m.mu.Unlock()
	for _, a := range all {
		a.mu.Lock()
		if a.client != nil && a.lastUsed.Before(before) {
			a.client.Close()
			a.client = nil
		}
		a.mu.Unlock()
	}
}
