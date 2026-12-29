// Package transport exposes the services over WebSocket + protobuf. HTTP is
// used only for what a socket can't do: cookies, large files and static files.
package transport

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tgtweaks/internal/account"
	"tgtweaks/internal/birthdays"
	"tgtweaks/internal/config"
	"tgtweaks/internal/domain"
	"tgtweaks/internal/live"
	"tgtweaks/internal/media"
	"tgtweaks/internal/pb"
	"tgtweaks/internal/store"
	"tgtweaks/internal/tts"
)

const (
	cookieName = "tgtweaks_session"
	sessionTTL = 30 * 24 * time.Hour
	ticketTTL  = time.Minute
)

type Server struct {
	cfg      config.Config
	store    *store.Store
	accounts *account.Manager
	live     *live.Service
	media    *media.Service
	tts      *tts.Engine
	birthday *birthdays.Service
	hub      *account.Hub[event]
	logins   *limiter
	ctx      context.Context // closes sockets on shutdown

	mu      sync.Mutex
	tickets map[string]ticket
}

// event is a push to all connections of an account; closed means "signed out".
type event struct {
	msg    *pb.ServerEnvelope
	closed bool
}

type ticket struct {
	account int64
	expires time.Time
}

func NewServer(ctx context.Context, cfg config.Config, st *store.Store, m *account.Manager, md *media.Service) *Server {
	s := &Server{
		cfg: cfg, store: st, accounts: m, media: md, ctx: ctx,
		tts: &tts.Engine{Python: cfg.TTSPython, Dir: cfg.TTSDir},
		hub: account.NewHub[event](), logins: newLimiter(10, 10*time.Minute), tickets: map[string]ticket{},
	}
	s.live = live.New(m, st, func(x domain.Share) {
		s.hub.Publish(x.AccountID, event{msg: &pb.ServerEnvelope{Payload: &pb.ServerEnvelope_ShareUpdated{ShareUpdated: share(x)}}})
	})
	pace := 350 * time.Millisecond // gentle enough for Telegram's limits on profiles
	if cfg.Demo {
		pace = 0
	}
	s.birthday = birthdays.New(ctx, m, st, pace, func(acc int64, u birthdays.Update) {
		s.hub.Publish(acc, event{msg: &pb.ServerEnvelope{Payload: &pb.ServerEnvelope_BirthdayScan{BirthdayScan: birthdayScan(u)}}})
	})
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws", s.serveWS)
	mux.HandleFunc("POST /api/session", s.createSession)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("POST /api/media", s.uploadMedia)
	mux.HandleFunc("GET /api/media/{id}", s.serveMedia)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	mux.HandleFunc("GET /", s.static)
	return headers(mux)
}

func headers(next http.Handler) http.Handler {
	const csp = "default-src 'self'; connect-src 'self' https://tiles.openfreemap.org; img-src 'self' data: blob: https://tiles.openfreemap.org; " +
		"media-src 'self' blob:; style-src 'self' 'unsafe-inline'; worker-src 'self' blob:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// static serves the built SPA; unknown paths fall back to index.html.
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	p := filepath.Join(s.cfg.WebDir, filepath.FromSlash(filepath.Clean("/"+r.URL.Path)))
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			http.NotFound(w, r)
			return
		}
		p = filepath.Join(s.cfg.WebDir, "index.html")
	}
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, p)
}

func (s *Server) originAllowed(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true // not a browser, so there are no ambient cookies to abuse
	}
	for _, a := range s.cfg.Origins {
		if a == o {
			return true
		}
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

// createSession swaps a one-time ticket, received over the socket, for a cookie.
func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	if !s.originAllowed(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id, ok := s.redeem(string(body))
	if !ok {
		http.Error(w, "ticket expired", http.StatusUnauthorized)
		return
	}
	token, err := s.store.CreateWebSession(r.Context(), id, sessionTTL)
	if err != nil {
		slog.Error("create session", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	s.setCookie(w, token, int(sessionTTL.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if !s.originAllowed(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	// Half-done cleanup is worse than a closed tab: finish even if the browser leaves.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	id, err := s.account(r)
	switch {
	case errors.Is(err, store.ErrNotFound):
	case err != nil:
		slog.Error("logout", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	default:
		if err := s.live.StopAll(ctx, id); err != nil && !domain.IsCode(err, domain.CodeUnauthorized) {
			slog.Warn("stop shares before logout", "err", err)
			http.Error(w, "could not stop live locations", http.StatusBadGateway)
			return
		}
		s.birthday.Purge(id)
		if err := s.accounts.Remove(ctx, id, true); err != nil {
			slog.Error("remove account", "err", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		s.media.Purge(id)
		s.hub.Publish(id, event{closed: true})
	}
	s.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setCookie(w http.ResponseWriter, v string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: v, Path: "/", MaxAge: age,
		HttpOnly: true, Secure: s.cfg.Secure, SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) account(r *http.Request) (int64, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return 0, store.ErrNotFound
	}
	return s.store.AccountByToken(r.Context(), c.Value)
}

func (s *Server) issue(id int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, t := range s.tickets {
		if now.After(t.expires) {
			delete(s.tickets, k)
		}
	}
	k := rand.Text()
	s.tickets[k] = ticket{id, now.Add(ticketTTL)}
	return k
}

func (s *Server) redeem(k string) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tickets[k]
	delete(s.tickets, k)
	return t.account, ok && time.Now().Before(t.expires)
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		// The last hop is the one our own proxy appended.
		hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if ip := strings.TrimSpace(hops[len(hops)-1]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limiter is a fixed-window counter per key.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*hits
}
type hits struct {
	n     int
	reset time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string]*hits{}}
}

func (l *limiter) allow(key string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	for k, h := range l.hits {
		if now.After(h.reset) {
			delete(l.hits, k)
		}
	}
	h := l.hits[key]
	if h == nil {
		h = &hits{reset: now.Add(l.window)}
		l.hits[key] = h
	}
	if h.n++; h.n > l.max {
		return h.reset.Sub(now), false
	}
	return 0, true
}
