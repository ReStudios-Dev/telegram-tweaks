package tg

import (
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tgtweaks/internal/domain"
)

func TestMembersPagingAndFiltering(t *testing.T) {
	c := with(func(in bin.Encoder) (bin.Encoder, error) {
		r := in.(*tg.ChannelsGetParticipantsRequest)
		page := &tg.ChannelsChannelParticipants{Count: 4}
		add := func(u *tg.User) {
			page.Participants = append(page.Participants, &tg.ChannelParticipant{UserID: u.ID})
			page.Users = append(page.Users, u)
		}
		switch r.Offset {
		case 0:
			add(&tg.User{ID: 1, AccessHash: 11, FirstName: "A"})
			add(&tg.User{ID: 2, Bot: true})
		case 2:
			add(&tg.User{ID: 1, AccessHash: 11, FirstName: "A"}) // the list shifted
			add(&tg.User{ID: 3, Self: true, FirstName: "Me"})
		default:
			t.Fatal("extra page", r.Offset)
		}
		return page, nil
	})
	got, partial, err := c.Members(ctx, channel)
	if err != nil || partial || len(got) != 2 || got[0].Peer.AccessHash != 11 || !got[1].Peer.Self {
		t.Fatal(got, partial, err)
	}
	c = with(func(bin.Encoder) (bin.Encoder, error) { return nil, tgerr.New(400, "CHAT_ADMIN_REQUIRED") })
	if _, _, err := c.Members(ctx, channel); !domain.IsCode(err, "MEMBERS_HIDDEN") {
		t.Fatal(err)
	}
}

func TestBirthday(t *testing.T) {
	full := &tg.UserFull{ID: 5, Settings: tg.PeerSettings{}, NotifySettings: tg.PeerNotifySettings{}}
	c := with(func(bin.Encoder) (bin.Encoder, error) { return &tg.UsersUserFull{FullUser: *full}, nil })
	if b, err := c.Birthday(ctx, domain.Peer{ID: 5}); err != nil || b != (domain.Birthday{}) {
		t.Fatal(b, err)
	}
	bd := tg.Birthday{Day: 29, Month: 2}
	full.SetBirthday(bd)
	if b, err := c.Birthday(ctx, domain.Peer{ID: 5}); err != nil || b != (domain.Birthday{Day: 29, Month: 2}) {
		t.Fatal(b, err)
	}
	bd.SetYear(1996)
	full.SetBirthday(bd)
	if b, err := c.Birthday(ctx, domain.Peer{ID: 5}); err != nil || b.Year != 1996 {
		t.Fatal(b, err)
	}
}
