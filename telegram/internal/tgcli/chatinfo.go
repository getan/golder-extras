package tgcli

import (
	"context"
	"fmt"
	"strings"

	"github.com/gotd/td/tg"
)

// ChatInfo is one conversation's details: the dialog header plus what the
// provider knows about the peer. Members is a count; MemberList is filled for
// small groups only, where the server returns the participant list anyway.
type ChatInfo struct {
	Chat
	About      string   `json:"about,omitempty"`
	Members    int      `json:"members,omitempty"`
	MemberList []Member `json:"member_list,omitempty"`
}

// Member is one participant shown in a small group.
type Member struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
}

// chatInfo reads the full record of one chat. A user, a basic group and a
// channel are three different server calls; the kind of the resolved peer picks
// which one is valid.
func chatInfo(ctx context.Context, api *tg.Client, chatID int64) (ChatInfo, error) {
	chat, err := resolveChat(ctx, api, chatID)
	if err != nil {
		return ChatInfo{}, err
	}
	info := ChatInfo{Chat: chat}
	switch peer := chat.peer.(type) {
	case *tg.InputPeerUser:
		res, err := api.UsersGetFullUser(ctx, &tg.InputUser{
			UserID: peer.UserID, AccessHash: peer.AccessHash})
		if err != nil {
			return ChatInfo{}, fmt.Errorf("chat info: %w", err)
		}
		info.About = res.FullUser.About
		return info, nil
	case *tg.InputPeerChat:
		res, err := api.MessagesGetFullChat(ctx, peer.ChatID)
		if err != nil {
			return ChatInfo{}, fmt.Errorf("chat info: %w", err)
		}
		full, ok := res.FullChat.(*tg.ChatFull)
		if !ok {
			return info, nil
		}
		info.About = full.About
		byID := userMap(res.Users)
		info.MemberList = membersFromParticipants(full.Participants, byID)
		info.Members = len(info.MemberList)
		return info, nil
	case *tg.InputPeerChannel:
		res, err := api.ChannelsGetFullChannel(ctx, &tg.InputChannel{
			ChannelID: peer.ChannelID, AccessHash: peer.AccessHash})
		if err != nil {
			return ChatInfo{}, fmt.Errorf("chat info: %w", err)
		}
		full, ok := res.FullChat.(*tg.ChannelFull)
		if !ok {
			return info, nil
		}
		info.About = full.About
		info.Members = full.ParticipantsCount
		return info, nil
	}
	return info, nil
}

// membersFromParticipants maps the participant records onto the user objects
// the same response carried. Only small groups return both.
func membersFromParticipants(p tg.ChatParticipantsClass, users map[int64]*tg.User) []Member {
	var out []Member
	add := func(id int64) {
		u, ok := users[id]
		if !ok {
			return
		}
		name := strings.TrimSpace(u.FirstName + " " + u.LastName)
		if name == "" {
			name = u.Username
		}
		out = append(out, Member{ID: u.ID, Name: name, Username: u.Username})
	}
	switch v := p.(type) {
	case *tg.ChatParticipants:
		for _, part := range v.Participants {
			switch pp := part.(type) {
			case *tg.ChatParticipant:
				add(pp.UserID)
			case *tg.ChatParticipantAdmin:
				add(pp.UserID)
			case *tg.ChatParticipantCreator:
				add(pp.UserID)
			}
		}
	}
	return out
}
