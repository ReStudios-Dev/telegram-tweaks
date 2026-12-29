package tg

import (
	"context"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"tgtweaks/internal/domain"
)

const maxMembers = 5000

func (c *client) Contacts(ctx context.Context) ([]domain.Chat, error) {
	res, err := c.api.ContactsGetContacts(ctx, 0)
	if err != nil {
		return nil, mapError(err)
	}
	list, ok := res.(*tg.ContactsContacts)
	if !ok {
		return nil, nil
	}
	var out []domain.Chat
	for _, p := range people(list.Users) {
		if !p.Peer.Self {
			out = append(out, p)
		}
	}
	return out, nil
}

func (c *client) Members(ctx context.Context, p domain.Peer) ([]domain.Chat, bool, error) {
	if p.Kind == domain.PeerChat {
		res, err := c.api.MessagesGetFullChat(ctx, p.ID)
		if err != nil {
			return nil, false, membersError(err)
		}
		full, ok := res.FullChat.(*tg.ChatFull)
		if !ok {
			return nil, false, domain.NewError("CHAT_UNAVAILABLE")
		}
		if _, hidden := full.Participants.(*tg.ChatParticipantsForbidden); hidden {
			return nil, false, domain.NewError("MEMBERS_HIDDEN")
		}
		return people(res.Users), false, nil
	}
	var out []domain.Chat
	seen := map[int64]bool{}
	for offset := 0; ; {
		res, err := c.api.ChannelsGetParticipants(ctx, &tg.ChannelsGetParticipantsRequest{
			Channel: &tg.InputChannel{ChannelID: p.ID, AccessHash: p.AccessHash},
			Filter:  &tg.ChannelParticipantsRecent{}, Offset: offset, Limit: 200,
		})
		if err != nil {
			return nil, false, membersError(err)
		}
		page, ok := res.(*tg.ChannelsChannelParticipants)
		if !ok {
			return out, false, nil
		}
		for _, x := range people(page.Users) {
			if !seen[x.Peer.ID] {
				seen[x.Peer.ID] = true
				out = append(out, x)
			}
		}
		offset += len(page.Participants)
		if len(page.Participants) == 0 || offset >= page.Count {
			// Telegram shows only a part of very big groups.
			return out, offset < page.Count, nil
		}
		if len(out) >= maxMembers {
			return out, true, nil
		}
	}
}

func membersError(err error) error {
	if tgerr.Is(err, "CHAT_ADMIN_REQUIRED") {
		return &domain.Error{Code: "MEMBERS_HIDDEN", Cause: err}
	}
	return mapError(err)
}

// people keeps only real users: bots and deleted accounts have no birthday.
func people(users []tg.UserClass) []domain.Chat {
	var out []domain.Chat
	for _, x := range users {
		u, ok := x.(*tg.User)
		if !ok || u.Bot || u.Deleted || u.Support {
			continue
		}
		out = append(out, domain.Chat{
			Peer: domain.Peer{Kind: domain.PeerUser, ID: u.ID, AccessHash: u.AccessHash, Self: u.Self},
			Kind: domain.ChatUser, Title: userName(u), Username: u.Username, Avatar: userAvatar(u),
		})
	}
	return out
}

// Birthday returns a zero value when the person has none or hides it from us.
func (c *client) Birthday(ctx context.Context, p domain.Peer) (domain.Birthday, error) {
	var id tg.InputUserClass = &tg.InputUser{UserID: p.ID, AccessHash: p.AccessHash}
	if p.Self {
		id = &tg.InputUserSelf{}
	}
	res, err := c.api.UsersGetFullUser(ctx, id)
	if err != nil {
		return domain.Birthday{}, mapError(err)
	}
	b, ok := res.FullUser.GetBirthday()
	if !ok {
		return domain.Birthday{}, nil
	}
	return domain.Birthday{Day: b.Day, Month: b.Month, Year: b.Year}, nil
}
