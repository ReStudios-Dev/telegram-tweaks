package transport

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"tgtweaks/internal/birthdays"
	"tgtweaks/internal/domain"
	"tgtweaks/internal/live"
	"tgtweaks/internal/pb"
	"tgtweaks/internal/store"
)

const (
	subprotocol    = "tgtweaks.v1"
	maxFrame       = 64 << 10
	requestTimeout = 90 * time.Second
	loginTimeout   = 10 * time.Minute
	// The browser pings every 20 s; silence longer than this means it is gone.
	readTimeout = 60 * time.Second
	maxInFlight = 8
)

// conn is one browser tab. account is fixed for its lifetime: after signing in
// the client reconnects with a cookie, so there is no privilege change midway.
type conn struct {
	s       *Server
	ws      *websocket.Conn
	ip      string
	account int64
	out     chan *pb.ServerEnvelope
	cancel  context.CancelFunc
	login   loginSlot
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	if !s.originAllowed(r) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	id, err := s.account(r)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("resolve session", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:       []string{subprotocol},
		InsecureSkipVerify: true, // the origin was checked above
	})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	if ws.Subprotocol() != subprotocol {
		ws.Close(websocket.StatusPolicyViolation, "unsupported protocol version")
		return
	}
	ws.SetReadLimit(maxFrame)

	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	c := &conn{s: s, ws: ws, ip: s.clientIP(r), account: id, out: make(chan *pb.ServerEnvelope, 64), cancel: cancel}
	c.serve(ctx)
}

func (c *conn) serve(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { c.writeLoop(ctx) })

	if c.account != 0 {
		unsubscribe := c.s.hub.Subscribe(c.account, func(e event) {
			if e.closed {
				c.cancel()
				return
			}
			c.send(e.msg)
		})
		defer unsubscribe()
	}
	c.greet(ctx)

	sem := make(chan struct{}, maxInFlight)
	for {
		readCtx, done := context.WithTimeout(ctx, readTimeout)
		typ, data, err := c.ws.Read(readCtx)
		done()
		if err != nil {
			break
		}
		var env pb.ClientEnvelope
		if typ != websocket.MessageBinary || proto.Unmarshal(data, &env) != nil {
			c.ws.Close(websocket.StatusUnsupportedData, "expected a protobuf envelope")
			break
		}
		sem <- struct{}{} // backpressure: stop reading when too much is in flight
		wg.Go(func() {
			defer func() { <-sem }()
			reqCtx, done := context.WithTimeout(ctx, requestTimeout)
			defer done()
			reply := c.handle(reqCtx, &env)
			reply.ReplyTo = env.Id
			c.send(reply)
		})
	}
	c.cancel()
	c.login.stop()
	wg.Wait()
}

// send never blocks: a client that can't keep up is disconnected and resyncs.
func (c *conn) send(m *pb.ServerEnvelope) {
	select {
	case c.out <- m:
	default:
		c.cancel()
	}
}

func (c *conn) writeLoop(ctx context.Context) {
	defer c.cancel()
	for {
		select {
		case <-ctx.Done():
			c.ws.Close(websocket.StatusGoingAway, "")
			return
		case m := <-c.out:
			b, err := proto.Marshal(m)
			if err != nil {
				slog.Error("marshal", "err", err)
				return
			}
			wctx, done := context.WithTimeout(ctx, 10*time.Second)
			err = c.ws.Write(wctx, websocket.MessageBinary, b)
			done()
			if err != nil {
				return
			}
		}
	}
}

// greet tells the client who it is; it is always the first frame.
func (c *conn) greet(ctx context.Context) {
	st := &pb.AuthState{State: &pb.AuthState_Anonymous{Anonymous: &pb.Anonymous{}}}
	if c.account != 0 {
		p, err := c.s.store.Profile(ctx, c.account)
		if err != nil {
			slog.Error("load profile", "err", err)
			c.cancel()
			return
		}
		st.State = &pb.AuthState_Ready{Ready: &pb.Profile{UserId: p.UserID, Name: p.Name, Username: p.Username, Avatar: p.Avatar}}
	}
	c.pushAuth(st)
}

func (c *conn) pushAuth(st *pb.AuthState) {
	st.Demo = c.s.cfg.Demo
	c.send(&pb.ServerEnvelope{Payload: &pb.ServerEnvelope_AuthState{AuthState: st}})
}

var ack = &pb.ServerEnvelope_Ack{Ack: &pb.Ack{}}

func (c *conn) handle(ctx context.Context, env *pb.ClientEnvelope) *pb.ServerEnvelope {
	var err error
	reply := &pb.ServerEnvelope{Payload: ack}
	if c.account == 0 {
		err = c.handleAnonymous(env)
	} else {
		err = c.handleAuthorized(ctx, env, reply)
	}
	if err != nil {
		reply.Payload = &pb.ServerEnvelope_Error{Error: c.toError(err)}
		if domain.IsCode(err, domain.CodeUnauthorized) && c.account != 0 {
			c.revoked()
		}
	}
	return reply
}

// revoked cleans up after the user ended our session from Telegram's device list.
func (c *conn) revoked() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c.s.birthday.Purge(c.account)
	if err := c.s.accounts.Remove(ctx, c.account, false); err != nil {
		slog.Error("remove revoked account", "err", err)
	}
	c.s.media.Purge(c.account)
	c.s.hub.Publish(c.account, event{closed: true})
}

func (c *conn) toError(err error) *pb.Error { return toError(err) }

func toError(err error) *pb.Error {
	e := domain.AsError(err)
	if e.Code == "INTERNAL" && !errors.Is(err, context.Canceled) {
		slog.Error("request failed", "err", err)
	}
	return &pb.Error{Code: e.Code, RetryAfterSec: uint32(e.RetryAfter.Round(time.Second) / time.Second)}
}

var phoneRe = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

func (c *conn) handleAnonymous(env *pb.ClientEnvelope) error {
	switch m := env.Payload.(type) {
	case *pb.ClientEnvelope_Ping:
		return nil
	case *pb.ClientEnvelope_StartPhoneLogin:
		phone := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(m.StartPhoneLogin.GetPhone())
		if !phoneRe.MatchString(phone) {
			return domain.NewError("BAD_PHONE")
		}
		return c.startLogin(func(ctx context.Context, p domain.Prompter) (domain.LoginResult, error) {
			return c.s.accounts.Gateway().LoginPhone(ctx, phone, p)
		})
	case *pb.ClientEnvelope_StartQrLogin:
		return c.startLogin(c.s.accounts.Gateway().LoginQR)
	case *pb.ClientEnvelope_SubmitCode:
		return c.login.submit(stepCode, strings.TrimSpace(m.SubmitCode.GetCode()))
	case *pb.ClientEnvelope_SubmitPassword:
		return c.login.submit(stepPassword, m.SubmitPassword.GetPassword())
	case *pb.ClientEnvelope_CancelLogin:
		c.login.stop()
		c.pushAuth(&pb.AuthState{State: &pb.AuthState_Anonymous{Anonymous: &pb.Anonymous{}}})
		return nil
	}
	return domain.NewError("SIGN_IN_REQUIRED")
}

func (c *conn) handleAuthorized(ctx context.Context, env *pb.ClientEnvelope, reply *pb.ServerEnvelope) error {
	switch m := env.Payload.(type) {
	case *pb.ClientEnvelope_Ping:
		return nil
	case *pb.ClientEnvelope_ListChats:
		chats, truncated, err := c.s.accounts.Chats(ctx, c.account, m.ListChats.GetRefresh())
		if err != nil {
			return err
		}
		list := &pb.ChatList{Truncated: truncated}
		for _, x := range chats {
			list.Chats = append(list.Chats, chat(x))
		}
		reply.Payload = &pb.ServerEnvelope_ChatList{ChatList: list}
		return nil
	case *pb.ClientEnvelope_ListShares:
		shares, err := c.s.live.List(ctx, c.account)
		if err != nil {
			return err
		}
		list := &pb.ShareList{}
		for _, x := range shares {
			list.Shares = append(list.Shares, share(x))
		}
		reply.Payload = &pb.ServerEnvelope_ShareList{ShareList: list}
		return nil
	case *pb.ClientEnvelope_StartShare:
		r := m.StartShare
		res, err := c.s.live.Start(ctx, c.account, r.GetChatIds(), point(r.GetPoint()), time.Duration(r.GetPeriodSec())*time.Second)
		return c.results(reply, res, err)
	case *pb.ClientEnvelope_MoveShare:
		res, err := c.s.live.Move(ctx, c.account, m.MoveShare.GetShareIds(), point(m.MoveShare.GetPoint()))
		return c.results(reply, res, err)
	case *pb.ClientEnvelope_StopShare:
		res, err := c.s.live.Stop(ctx, c.account, m.StopShare.GetShareIds())
		return c.results(reply, res, err)
	case *pb.ClientEnvelope_SendMedia:
		res, err := c.s.media.Send(ctx, c.account, m.SendMedia.GetMediaId(), m.SendMedia.GetChatIds())
		if err != nil {
			return err
		}
		out := &pb.MediaResults{}
		for _, r := range res {
			item := &pb.MediaResult{ChatId: r.ChatID}
			if r.Err != nil {
				if domain.IsCode(r.Err, domain.CodeUnauthorized) {
					return r.Err
				}
				item.Error = c.toError(r.Err)
			}
			out.Results = append(out.Results, item)
		}
		reply.Payload = &pb.ServerEnvelope_MediaResults{MediaResults: out}
		return nil
	case *pb.ClientEnvelope_StartBirthdayScan:
		u, err := c.s.birthday.Start(ctx, c.account, m.StartBirthdayScan.GetSource())
		if err != nil {
			return err
		}
		reply.Payload = &pb.ServerEnvelope_BirthdayScan{BirthdayScan: birthdayScan(u)}
		return nil
	case *pb.ClientEnvelope_StopBirthdayScan:
		c.s.birthday.Stop(c.account)
		return nil
	case *pb.ClientEnvelope_ListVoices:
		list := &pb.VoiceList{}
		for _, v := range c.s.tts.Voices() {
			list.Voices = append(list.Voices, &pb.Voice{Id: v.ID, Name: v.Name, Female: v.Female, Language: v.Language})
		}
		reply.Payload = &pb.ServerEnvelope_VoiceList{VoiceList: list}
		return nil
	case *pb.ClientEnvelope_Synthesize:
		r := m.Synthesize
		text, err := c.s.tts.Check(r.GetVoiceId(), r.GetText(), r.GetSpeed())
		if err != nil {
			return err
		}
		it, err := c.s.media.Generate(ctx, c.account, func(ctx context.Context, path string) error {
			return c.s.tts.Speak(ctx, r.GetVoiceId(), text, r.GetSpeed(), path)
		})
		if err != nil {
			return err
		}
		reply.Payload = &pb.ServerEnvelope_MediaInfo{MediaInfo: mediaInfo(it)}
		return nil
	}
	return domain.NewError("UNKNOWN_REQUEST")
}

func (c *conn) results(reply *pb.ServerEnvelope, res []live.Result, err error) error {
	if err != nil {
		return err
	}
	out := &pb.ShareResults{}
	for _, r := range res {
		item := &pb.ShareResult{ChatId: r.ChatID}
		if r.Err != nil {
			if domain.IsCode(r.Err, domain.CodeUnauthorized) {
				return r.Err
			}
			item.Outcome = &pb.ShareResult_Error{Error: c.toError(r.Err)}
		} else {
			item.Outcome = &pb.ShareResult_Share{Share: share(r.Share)}
		}
		out.Results = append(out.Results, item)
	}
	reply.Payload = &pb.ServerEnvelope_ShareResults{ShareResults: out}
	return nil
}

func point(p *pb.GeoPoint) domain.Point {
	if p == nil {
		return domain.Point{Lat: 1000} // fails validation; a missing point isn't 0,0
	}
	return domain.Point{Lat: p.Lat, Lng: p.Lng}
}

func share(x domain.Share) *pb.Share {
	out := &pb.Share{
		Id: x.ID, ChatId: x.Peer.Key(), ChatTitle: x.ChatTitle, Point: &pb.GeoPoint{Lat: x.Point.Lat, Lng: x.Point.Lng},
		StartedAt: x.StartedAt.Unix(), UpdatedAt: x.UpdatedAt.Unix(), Ended: x.Ended,
	}
	if !x.ExpiresAt.IsZero() {
		out.ExpiresAt = x.ExpiresAt.Unix()
	}
	return out
}

func birthdayScan(u birthdays.Update) *pb.BirthdayScan {
	out := &pb.BirthdayScan{
		ScanId: u.ScanID, Seq: u.Seq, Source: u.Source, Total: uint32(u.Total), Checked: uint32(u.Checked),
		Running: u.Running, More: u.More, Truncated: u.Truncated,
	}
	if !u.PausedUntil.IsZero() {
		out.PausedUntil = u.PausedUntil.Unix()
	}
	if u.Err != nil {
		out.Error = toError(u.Err)
	}
	for _, f := range u.People {
		out.People = append(out.People, &pb.BirthdayPerson{
			ChatId: f.Person.Peer.Key(), Name: f.Person.Title, Username: f.Person.Username, Avatar: f.Person.Avatar,
			Day: uint32(f.Birthday.Day), Month: uint32(f.Birthday.Month), Year: uint32(f.Birthday.Year),
		})
	}
	return out
}

func chat(x domain.Chat) *pb.Chat {
	kinds := map[domain.ChatKind]pb.Chat_Kind{
		domain.ChatUser: pb.Chat_KIND_USER, domain.ChatBot: pb.Chat_KIND_BOT,
		domain.ChatGroup: pb.Chat_KIND_GROUP, domain.ChatSelf: pb.Chat_KIND_SELF,
	}
	return &pb.Chat{Id: x.Peer.Key(), Kind: kinds[x.Kind], Title: x.Title, Username: x.Username, Members: uint32(x.Members), Avatar: x.Avatar}
}
