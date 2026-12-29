package transport

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"tgtweaks/internal/account"
	"tgtweaks/internal/config"
	"tgtweaks/internal/demo"
	"tgtweaks/internal/media"
	"tgtweaks/internal/pb"
	"tgtweaks/internal/store"
)

type env struct {
	*testing.T
	url string
}

func setup(t *testing.T) env {
	t.Helper()
	st, err := store.Open(":memory:", make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	accounts := account.NewManager(&demo.Gateway{}, st)
	md, err := media.New(accounts)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(NewServer(ctx, config.Config{Demo: true, TTSDir: "../../data/tts/voices", TTSPython: "../../data/tts/venv/bin/python"}, st, accounts, md).Handler())
	t.Cleanup(func() { cancel(); srv.Close(); md.Close(); st.Close() })
	return env{t, srv.URL}
}

type tab struct {
	env
	ws     *websocket.Conn
	id     uint64
	pushes []*pb.ServerEnvelope
}

func (e env) open(cookie string) *tab {
	e.Helper()
	h := http.Header{}
	if cookie != "" {
		h.Set("Cookie", cookie)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, e.url+"/ws", &websocket.DialOptions{HTTPHeader: h, Subprotocols: []string{subprotocol}})
	if err != nil {
		e.Fatal(err)
	}
	e.Cleanup(func() { ws.CloseNow() })
	return &tab{env: e, ws: ws}
}

func (t *tab) read() *pb.ServerEnvelope {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, b, err := t.ws.Read(ctx)
	if err != nil {
		t.Fatal("read:", err)
	}
	m := &pb.ServerEnvelope{}
	if err := proto.Unmarshal(b, m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (t *tab) push() *pb.ServerEnvelope {
	t.Helper()
	if len(t.pushes) > 0 {
		m := t.pushes[0]
		t.pushes = t.pushes[1:]
		return m
	}
	m := t.read()
	if m.ReplyTo != 0 {
		t.Fatalf("expected a push, got reply %v", m)
	}
	return m
}

func (t *tab) call(m *pb.ClientEnvelope) *pb.ServerEnvelope {
	t.Helper()
	t.id++
	m.Id = t.id
	b, _ := proto.Marshal(m)
	if err := t.ws.Write(context.Background(), websocket.MessageBinary, b); err != nil {
		t.Fatal(err)
	}
	for {
		r := t.read()
		if r.ReplyTo == t.id {
			return r
		}
		t.pushes = append(t.pushes, r)
	}
}

func phone(p string) *pb.ClientEnvelope {
	return &pb.ClientEnvelope{Payload: &pb.ClientEnvelope_StartPhoneLogin{StartPhoneLogin: &pb.StartPhoneLogin{Phone: p}}}
}
func code(c string) *pb.ClientEnvelope {
	return &pb.ClientEnvelope{Payload: &pb.ClientEnvelope_SubmitCode{SubmitCode: &pb.SubmitCode{Code: c}}}
}
func password(p string) *pb.ClientEnvelope {
	return &pb.ClientEnvelope{Payload: &pb.ClientEnvelope_SubmitPassword{SubmitPassword: &pb.SubmitPassword{Password: p}}}
}
func start(ids []string, p *pb.GeoPoint, sec uint32) *pb.ClientEnvelope {
	return &pb.ClientEnvelope{Payload: &pb.ClientEnvelope_StartShare{StartShare: &pb.StartShare{ChatIds: ids, Point: p, PeriodSec: sec}}}
}
func list() *pb.ClientEnvelope {
	return &pb.ClientEnvelope{Payload: &pb.ClientEnvelope_ListShares{ListShares: &pb.ListShares{}}}
}

func (e env) post(path, body, cookie, origin string) *http.Response {
	e.Helper()
	r, _ := http.NewRequest("POST", e.url+path, strings.NewReader(body))
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		e.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res
}

func (e env) signIn() string {
	e.Helper()
	t := e.open("")
	if t.push().GetAuthState().GetAnonymous() == nil {
		e.Fatal("first frame must be anonymous state")
	}
	t.call(phone("+380 50 000 00 01"))
	if t.push().GetAuthState().GetWaitCode().GetLength() != 5 {
		e.Fatal("expected a code prompt")
	}
	t.call(code(demo.Code))
	tk := t.push().GetAuthState().GetTicket().GetTicket()
	res := e.post("/api/session", tk, "", "")
	if res.StatusCode != http.StatusNoContent {
		e.Fatal("session:", res.Status)
	}
	if again := e.post("/api/session", tk, "", ""); again.StatusCode != http.StatusUnauthorized {
		e.Fatal("a ticket must work once, got", again.Status)
	}
	c := res.Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		e.Fatal("weak cookie")
	}
	return c.Name + "=" + c.Value
}

func TestWrongCodeAndPasswordCanBeRetried(t *testing.T) {
	c := setup(t).open("")
	c.push()
	if got := c.call(code("1")).GetError().GetCode(); got != "WRONG_STEP" {
		t.Fatal(got)
	}
	c.call(phone("+380500000002"))
	c.push()
	c.call(code("00000"))
	if s := c.push().GetAuthState(); s.GetWaitCode() == nil || s.GetError().GetCode() != "BAD_CODE" {
		t.Fatal(s)
	}
	c.call(code(demo.Code))
	if s := c.push().GetAuthState(); s.GetWaitPassword() == nil || s.GetError() != nil {
		t.Fatal(s)
	}
	c.call(password("nope"))
	if s := c.push().GetAuthState(); s.GetError().GetCode() != "BAD_PASSWORD" {
		t.Fatal(s)
	}
	c.call(password(demo.Password))
	if c.push().GetAuthState().GetTicket().GetTicket() == "" {
		t.Fatal("no ticket")
	}
}

func TestLiveLifecycleAcrossTabs(t *testing.T) {
	e := setup(t)
	cookie := e.signIn()
	a, b := e.open(cookie), e.open(cookie)
	if a.push().GetAuthState().GetReady().GetName() == "" {
		t.Fatal("not ready")
	}
	b.push()

	at := &pb.GeoPoint{Lat: 50.45, Lng: 30.52}
	res := a.call(start([]string{"u101", "s202", "s207", "u999"}, at, 3600)).GetShareResults().GetResults()
	if len(res) != 4 || res[0].GetShare() == nil || res[1].GetShare() == nil {
		t.Fatal(res)
	}
	if res[2].GetError().GetCode() != "CHAT_FORBIDDEN" || res[3].GetError().GetCode() != "CHAT_UNAVAILABLE" {
		t.Fatal("partial failure:", res)
	}
	b.push()
	b.push()
	if c := a.call(start([]string{"u101"}, at, 3600)).GetShareResults().GetResults()[0].GetError().GetCode(); c != "ALREADY_LIVE" {
		t.Fatal(c)
	}

	ids := []string{res[0].GetShare().Id, res[1].GetShare().Id}
	to := &pb.GeoPoint{Lat: 50.46, Lng: 30.53}
	moved := a.call(&pb.ClientEnvelope{Payload: &pb.ClientEnvelope_MoveShare{MoveShare: &pb.MoveShare{ShareIds: ids, Point: to}}}).GetShareResults().GetResults()
	if len(moved) != 2 || moved[1].GetShare().GetPoint().GetLat() != 50.46 {
		t.Fatal(moved)
	}
	if p := b.push().GetShareUpdated().GetPoint().GetLat(); p != 50.46 {
		t.Fatal("second tab did not see the move:", p)
	}
	a.call(&pb.ClientEnvelope{Payload: &pb.ClientEnvelope_StopShare{StopShare: &pb.StopShare{ShareIds: ids[:1]}}})
	left := a.call(list()).GetShareList().GetShares()
	if len(left) != 1 || left[0].ChatId != "s202" {
		t.Fatal(left)
	}
}

func TestValidation(t *testing.T) {
	e := setup(t)
	anon := e.open("")
	anon.push()
	if c := anon.call(list()).GetError().GetCode(); c != "SIGN_IN_REQUIRED" {
		t.Fatal(c)
	}
	c := e.open(e.signIn())
	c.push()
	ok := &pb.GeoPoint{Lat: 1, Lng: 1}
	for want, m := range map[string]*pb.ClientEnvelope{
		"BAD_POINT":        start([]string{"u101"}, nil, 3600),
		"BAD_PERIOD":       start([]string{"u101"}, ok, 5),
		"NO_TARGETS":       start(nil, ok, 3600),
		"TOO_MANY_TARGETS": start(strings.Split(strings.Repeat("a b c d e ", 5)+"1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19", " "), ok, 3600),
		"UNKNOWN_REQUEST":  {},
	} {
		if got := c.call(m).GetError().GetCode(); got != want {
			t.Errorf("want %s, got %s", want, got)
		}
	}
}

func TestLogoutEverywhere(t *testing.T) {
	e := setup(t)
	cookie := e.signIn()
	c := e.open(cookie)
	c.push()
	if r := e.post("/api/logout", "", cookie, "https://evil.example"); r.StatusCode != http.StatusForbidden {
		t.Fatal("cross-origin logout:", r.Status)
	}
	if r := e.post("/api/logout", "", cookie, ""); r.StatusCode != http.StatusNoContent {
		t.Fatal(r.Status)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := c.ws.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatal("open tab must be disconnected, got", err)
	}
	again := e.open(cookie)
	if again.push().GetAuthState().GetAnonymous() == nil {
		t.Fatal("cookie still works")
	}
}

func TestForeignOriginCannotOpenSocket(t *testing.T) {
	e := setup(t)
	_, res, err := websocket.Dial(context.Background(), e.url+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"https://evil.example"}}, Subprotocols: []string{subprotocol},
	})
	if err == nil || res.StatusCode != http.StatusForbidden {
		t.Fatal("expected 403, got", err)
	}
}
