// Package tg implements domain.Gateway over MTProto (gotd/td).
package tg

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/telegram/thumbnail"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tgtweaks/internal/domain"
)

type Gateway struct {
	appID   int
	appHash string
	dcList  dcs.List
	dc      int
	signUp  bool // only for Telegram's test servers
}

func New(appID int, appHash string) *Gateway { return &Gateway{appID: appID, appHash: appHash} }

func (g *Gateway) client(st session.Storage, h telegram.UpdateHandler) *telegram.Client {
	return telegram.NewClient(g.appID, g.appHash, telegram.Options{
		SessionStorage: st,
		UpdateHandler:  h, // nil turns updates off
		DCList:         g.dcList,
		DC:             g.dc,
		Device: telegram.DeviceConfig{
			DeviceModel:    "Telegram Tweaks",
			AppVersion:     "1.0",
			SystemLangCode: "ru",
			LangCode:       "ru",
		},
	})
}

func (g *Gateway) login(ctx context.Context, h telegram.UpdateHandler, flow func(context.Context, *telegram.Client) error) (domain.LoginResult, error) {
	st := &session.StorageMemory{}
	c := g.client(st, h)
	var res domain.LoginResult
	err := c.Run(ctx, func(ctx context.Context) error {
		if err := flow(ctx, c); err != nil {
			return err
		}
		self, err := c.Self(ctx)
		if err != nil {
			return err
		}
		res.Profile = profile(self)
		return nil
	})
	if err != nil {
		return res, mapError(err)
	}
	res.Session, err = st.Bytes(nil)
	return res, err
}

func (g *Gateway) LoginPhone(ctx context.Context, phone string, p domain.Prompter) (domain.LoginResult, error) {
	return g.login(ctx, nil, func(ctx context.Context, c *telegram.Client) error {
		s := auth.NewSession(c.Auth(), phone, auth.SessionOptions{})
		st, err := s.Start(ctx)
		if err != nil {
			return err
		}
		for {
			var next auth.State
			switch v := st.(type) {
			case auth.Ready:
				return nil
			case auth.WaitCode:
				ch, n := codeChannel(v.Type)
				next, err = retry(ctx,
					func(prev error) (string, error) { return p.Code(ctx, ch, n, prev) },
					func(code string) (auth.State, error) { return s.Code(ctx, code) })
			case auth.WaitEmailCode:
				next, err = retry(ctx,
					func(prev error) (string, error) { return p.Code(ctx, domain.CodeEmail, v.Length, prev) },
					func(code string) (auth.State, error) { return s.EmailCode(ctx, code) })
			case auth.WaitPassword:
				next, err = retry(ctx,
					func(prev error) (string, error) { return p.Password(ctx, v.Hint, prev) },
					func(pw string) (auth.State, error) { return s.Password(ctx, auth.PasswordHashFor([]byte(pw))) })
			case auth.WaitRegistration:
				if !g.signUp {
					return domain.NewError("NOT_REGISTERED")
				}
				next, err = s.SignUp(ctx, "Tweaks", "Test")
			default:
				// Email binding and paid SMS can only be done in an official app.
				return domain.NewError("USE_OFFICIAL_APP")
			}
			if err != nil {
				return err
			}
			st = next
		}
	})
}

func (g *Gateway) LoginQR(ctx context.Context, p domain.Prompter) (domain.LoginResult, error) {
	d := tg.NewUpdateDispatcher()
	loggedIn := qrlogin.OnLoginToken(d)
	return g.login(ctx, d, func(ctx context.Context, c *telegram.Client) error {
		_, err := c.QR().Auth(ctx, loggedIn, func(ctx context.Context, t qrlogin.Token) error {
			return p.ShowQR(ctx, t.URL(), t.Expires())
		})
		if !tgerr.Is(err, "SESSION_PASSWORD_NEEDED") {
			return err
		}
		pw, err := c.API().AccountGetPassword(ctx)
		if err != nil {
			return err
		}
		_, err = retry(ctx,
			func(prev error) (string, error) { return p.Password(ctx, pw.Hint, prev) },
			func(s string) (*tg.AuthAuthorization, error) { return c.Auth().Password(ctx, s) })
		return err
	})
}

// retry asks again while the only problem is what the human typed.
func retry[T any](ctx context.Context, ask func(prev error) (string, error), submit func(string) (T, error)) (T, error) {
	var prev error
	for {
		text, err := ask(prev)
		if err != nil {
			var zero T
			return zero, err
		}
		v, err := submit(text)
		if err == nil {
			return v, nil
		}
		prev = mapError(err)
		if ctx.Err() != nil || !(domain.IsCode(prev, "BAD_CODE") || domain.IsCode(prev, "BAD_PASSWORD")) {
			return v, err
		}
	}
}

func codeChannel(t tg.AuthSentCodeTypeClass) (domain.CodeChannel, int) {
	switch v := t.(type) {
	case *tg.AuthSentCodeTypeApp:
		return domain.CodeApp, v.Length
	case *tg.AuthSentCodeTypeCall:
		return domain.CodeCall, v.Length
	case *tg.AuthSentCodeTypeSMS:
		return domain.CodeSMS, v.Length
	}
	return domain.CodeSMS, 0
}

// mapError turns Telegram RPC errors into stable codes.
func mapError(err error) error {
	if err == nil {
		return nil
	}
	var known *domain.Error
	if errors.As(err, &known) {
		return err
	}
	wrap := func(code string) error { return &domain.Error{Code: code, Cause: err} }
	if d, ok := tgerr.AsFloodWait(err); ok {
		return &domain.Error{Code: "FLOOD_WAIT", RetryAfter: d, Cause: err}
	}
	if errors.Is(err, auth.ErrPasswordInvalid) {
		return wrap("BAD_PASSWORD")
	}
	if rpc, ok := tgerr.As(err); ok {
		switch rpc.Type {
		case "PHONE_CODE_INVALID", "PHONE_CODE_EMPTY", "CODE_INVALID", "EMAIL_VERIFY_EXPIRED":
			return wrap("BAD_CODE")
		case "PHONE_CODE_EXPIRED":
			return wrap("CODE_EXPIRED")
		case "PASSWORD_HASH_INVALID":
			return wrap("BAD_PASSWORD")
		case "PHONE_NUMBER_INVALID":
			return wrap("BAD_PHONE")
		case "PHONE_NUMBER_BANNED", "USER_DEACTIVATED", "USER_DEACTIVATED_BAN":
			return wrap("ACCOUNT_BANNED")
		case "PHONE_PASSWORD_FLOOD", "PEER_FLOOD":
			return wrap("TOO_MANY_ATTEMPTS")
		case "API_ID_INVALID", "API_ID_PUBLISHED_FLOOD":
			return wrap("BAD_API_ID")
		case "MESSAGE_ID_INVALID", "MESSAGE_EDIT_TIME_EXPIRED", "MEDIA_PREV_INVALID":
			return wrap(domain.CodeShareEnded)
		case "USER_IS_BLOCKED", "YOU_BLOCKED_USER", "INPUT_USER_DEACTIVATED", "PEER_ID_INVALID", "PRIVACY_PREMIUM_REQUIRED":
			return wrap("CHAT_UNAVAILABLE")
		}
		// Before the generic CHAT_ rule: the chat itself is fine, only this type isn't allowed.
		if strings.Contains(rpc.Type, "VOICE") || strings.Contains(rpc.Type, "ROUNDVIDEO") {
			return wrap("MEDIA_FORBIDDEN")
		}
		if strings.HasPrefix(rpc.Type, "CHAT_") || strings.HasPrefix(rpc.Type, "CHANNEL_") || rpc.Type == "USER_BANNED_IN_CHANNEL" {
			return wrap("CHAT_FORBIDDEN")
		}
		if rpc.Code == 401 {
			return wrap(domain.CodeUnauthorized)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return wrap("TELEGRAM_TIMEOUT")
	}
	return err
}

func profile(u *tg.User) domain.Profile {
	return domain.Profile{UserID: u.ID, Name: userName(u), Username: u.Username, Avatar: userAvatar(u)}
}

func userName(u *tg.User) string {
	if n := strings.TrimSpace(u.FirstName + " " + u.LastName); n != "" {
		return n
	}
	if u.Username != "" {
		return "@" + u.Username
	}
	return "Без имени"
}

func userAvatar(u *tg.User) []byte {
	if p, ok := u.Photo.(*tg.UserProfilePhoto); ok {
		return expand(p.StrippedThumb)
	}
	return nil
}

// expand restores a JPEG from the tiny preview Telegram embeds into chat lists,
// so avatars cost no extra requests.
func expand(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	img, err := thumbnail.Expand(b)
	if err != nil {
		return nil
	}
	return img
}

const connectTimeout = 30 * time.Second
