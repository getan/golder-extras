package tgcli

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/tg"
)

// Chat is one dialog as the terminal and the agent see it.
type Chat struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	Username string `json:"username,omitempty"`
	Unread   int    `json:"unread,omitempty"`
	Preview  string `json:"preview,omitempty"`

	peer tg.InputPeerClass
}

// Message is one history entry.
type Message struct {
	ID     int    `json:"id"`
	Date   int    `json:"date"`
	Out    bool   `json:"out"`
	Sender string `json:"sender,omitempty"`
	Text   string `json:"text,omitempty"`
	Media  *Media `json:"media,omitempty"`
}

// Media describes one attachment without downloading it. Text messages have
// no media; a caption stays in Text.
type Media struct {
	Kind     string `json:"kind"`
	Name     string `json:"name,omitempty"`
	MIME     string `json:"mime,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Duration int    `json:"duration,omitempty"`
}

// Status is the signed-in account and daemon state.
type Status struct {
	Daemon     bool   `json:"daemon"`
	Authorized bool   `json:"authorized"`
	UserID     int64  `json:"user_id,omitempty"`
	UserName   string `json:"user_name,omitempty"`
	Username   string `json:"username,omitempty"`
}

const maxMessageRunes = 4000

// status reads the account state. Unauthorized is not an error: the terminal
// needs to say "run login" rather than show a protocol failure.
func status(ctx context.Context, client *telegram.Client) (*Status, error) {
	st, err := client.Auth().Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("read authorization status: %w", err)
	}
	out := &Status{Daemon: true}
	if !st.Authorized || st.User == nil {
		return out, nil
	}
	name := strings.TrimSpace(st.User.FirstName + " " + st.User.LastName)
	if name == "" {
		name = st.User.Username
	}
	out.Authorized, out.UserID, out.UserName, out.Username = true, st.User.ID, name, st.User.Username
	return out, nil
}

// listChats returns the newest dialogs with titles and a last-message preview.
func listChats(ctx context.Context, api *tg.Client, limit int) ([]Chat, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	res, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{
		Limit: limit, OffsetPeer: &tg.InputPeerEmpty{},
	})
	if err != nil {
		return nil, fmt.Errorf("list dialogs: %w", err)
	}
	var dialogs []tg.DialogClass
	var messages []tg.MessageClass
	var chats []tg.ChatClass
	var users []tg.UserClass
	switch d := res.(type) {
	case *tg.MessagesDialogs:
		dialogs, messages, chats, users = d.Dialogs, d.Messages, d.Chats, d.Users
	case *tg.MessagesDialogsSlice:
		dialogs, messages, chats, users = d.Dialogs, d.Messages, d.Chats, d.Users
	default:
		return nil, fmt.Errorf("unexpected dialogs type %T", res)
	}
	byUser := make(map[int64]*tg.User, len(users))
	for _, u := range users {
		if user, ok := u.(*tg.User); ok {
			byUser[user.ID] = user
		}
	}
	byChat := make(map[int64]tg.ChatClass, len(chats))
	for _, c := range chats {
		switch v := c.(type) {
		case *tg.Chat:
			byChat[v.ID] = v
		case *tg.Channel:
			byChat[v.ID] = v
		}
	}
	previews := make(map[int]string, len(messages))
	for _, m := range messages {
		if msg, ok := m.(*tg.Message); ok {
			previews[msg.ID] = oneLine(msg.Message)
		}
	}
	out := make([]Chat, 0, len(dialogs))
	for _, dc := range dialogs {
		d, ok := dc.(*tg.Dialog)
		if !ok {
			continue
		}
		chat, ok := chatFromPeer(d.Peer, byUser, byChat)
		if !ok {
			continue
		}
		chat.Unread = d.UnreadCount
		chat.Preview = previews[d.TopMessage]
		out = append(out, chat)
	}
	return out, nil
}

func chatFromPeer(peer tg.PeerClass, users map[int64]*tg.User, chats map[int64]tg.ChatClass) (Chat, bool) {
	switch p := peer.(type) {
	case *tg.PeerUser:
		u, ok := users[p.UserID]
		if !ok {
			return Chat{}, false
		}
		title := strings.TrimSpace(u.FirstName + " " + u.LastName)
		if title == "" {
			title = u.Username
		}
		return Chat{ID: u.ID, Kind: "user", Title: title, Username: u.Username,
			peer: &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}}, true
	case *tg.PeerChat:
		c, ok := chats[p.ChatID].(*tg.Chat)
		if !ok {
			return Chat{}, false
		}
		return Chat{ID: c.ID, Kind: "chat", Title: c.Title,
			peer: &tg.InputPeerChat{ChatID: c.ID}}, true
	case *tg.PeerChannel:
		c, ok := chats[p.ChannelID].(*tg.Channel)
		if !ok {
			return Chat{}, false
		}
		return Chat{ID: c.ID, Kind: "channel", Title: c.Title, Username: c.Username,
			peer: &tg.InputPeerChannel{ChannelID: c.ID, AccessHash: c.AccessHash}}, true
	}
	return Chat{}, false
}

// resolveChat turns a bare id into a peer. The dialog page is tried first
// because that call also returns the title and unread count for free, but it is
// not the boundary of what can be addressed: an id from an older conversation
// is resolved explicitly instead of being rejected.
func resolveChat(ctx context.Context, api *tg.Client, chatID int64) (Chat, error) {
	if chats, err := listChats(ctx, api, 100); err == nil {
		for _, c := range chats {
			if c.ID == chatID {
				return c, nil
			}
		}
	}
	if chat, err := lookupPeer(ctx, api, chatID); err == nil {
		return chat, nil
	}
	// A saved contact you have never chatted with has no dialog page entry, so
	// the two paths above miss it. The address book carries its access hash,
	// which is what reading history or sending to that user needs.
	return findContact(ctx, api, chatID)
}

// lookupPeer resolves one id without the dialog-page limit. getPeerDialogs
// accepts a bare peer reference and answers with the full user/chat/channel
// constructor, which is where the access_hash a peer needs comes from.
//
// Telegram ids are positive within their own type, and the same numeric id can
// exist as a user and as a channel, so the request carries the id in all three
// shapes at once. Only the shape the server recognizes comes back; that is
// cheaper and less error-prone than guessing the type from the id range.
func lookupPeer(ctx context.Context, api *tg.Client, chatID int64) (Chat, error) {
	dialogs := []tg.InputDialogPeerClass{
		&tg.InputDialogPeer{Peer: &tg.InputPeerUser{UserID: chatID}},
		&tg.InputDialogPeer{Peer: &tg.InputPeerChat{ChatID: chatID}},
		&tg.InputDialogPeer{Peer: &tg.InputPeerChannel{ChannelID: chatID}},
	}
	res, err := api.MessagesGetPeerDialogs(ctx, dialogs)
	if err != nil {
		return Chat{}, fmt.Errorf("resolve chat %d: %w", chatID, err)
	}
	byUser := make(map[int64]*tg.User, len(res.Users))
	for _, u := range res.Users {
		if user, ok := u.(*tg.User); ok {
			byUser[user.ID] = user
		}
	}
	byChat := make(map[int64]tg.ChatClass, len(res.Chats))
	for _, c := range res.Chats {
		switch v := c.(type) {
		case *tg.Chat:
			byChat[v.ID] = v
		case *tg.Channel:
			byChat[v.ID] = v
		}
	}
	for _, dc := range res.Dialogs {
		if d, ok := dc.(*tg.Dialog); ok {
			if chat, ok := chatFromPeer(d.Peer, byUser, byChat); ok && chat.ID == chatID {
				return chat, nil
			}
		}
	}
	return Chat{}, fmt.Errorf("chat %d not found: Telegram did not return it by id (it may be a private peer this account is not part of)", chatID)
}

// readHistory returns messages of one chat, oldest first. offsetID reads older
// than that message, which is how a long conversation is paged backwards.
func readHistory(ctx context.Context, api *tg.Client, chatID int64, limit, offsetID int) ([]Message, error) {
	target, err := resolveChat(ctx, api, chatID)
	if err != nil {
		return nil, err
	}
	return readHistoryPeer(ctx, api, target, limit, offsetID)
}

// readHistoryPeer is the history call for an already-resolved peer, which the
// username path needs: that peer may be neither a contact nor a dialog.
func readHistoryPeer(ctx context.Context, api *tg.Client, target Chat, limit, offsetID int) ([]Message, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	req := &tg.MessagesGetHistoryRequest{Peer: target.peer, Limit: limit}
	if offsetID > 0 {
		req.OffsetID = offsetID
	}
	res, err := api.MessagesGetHistory(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	var raw []tg.MessageClass
	switch m := res.(type) {
	case *tg.MessagesMessages:
		raw = m.Messages
	case *tg.MessagesMessagesSlice:
		raw = m.Messages
	case *tg.MessagesChannelMessages:
		raw = m.Messages
	default:
		return nil, fmt.Errorf("unexpected history type %T", res)
	}
	out := make([]Message, 0, len(raw))
	for _, m := range raw {
		msg, ok := m.(*tg.Message)
		if !ok {
			continue
		}
		ref := mediaRefOf(msg)
		entry := Message{ID: msg.ID, Date: msg.Date, Out: msg.Out,
			Sender: peerLabel(msg.FromID), Text: clip(msg.Message, maxMessageRunes)}
		if ref.Kind != MediaNone {
			entry.Media = &Media{Kind: ref.Kind, Name: ref.Name, MIME: ref.MIME,
				Size: ref.Size, Duration: ref.Duration}
		}
		if entry.Text == "" && entry.Media == nil {
			continue
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// sendMessage posts text into one chat.
func sendMessage(ctx context.Context, api *tg.Client, chatID int64, text string) error {
	target, err := resolveChat(ctx, api, chatID)
	if err != nil {
		return err
	}
	return sendToPeer(ctx, api, target, text, 0)
}

// sendToPeer posts text to a resolved peer, optionally as a reply.
func sendToPeer(ctx context.Context, api *tg.Client, target Chat, text string, replyTo int) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("message text is empty")
	}
	sender := message.NewSender(api).To(target.peer)
	var (
		err error
	)
	if replyTo > 0 {
		_, err = sender.Reply(replyTo).Text(ctx, text)
	} else {
		_, err = sender.Text(ctx, text)
	}
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	return nil
}

func peerLabel(p tg.PeerClass) string {
	switch v := p.(type) {
	case *tg.PeerUser:
		return fmt.Sprintf("user:%d", v.UserID)
	case *tg.PeerChat:
		return fmt.Sprintf("chat:%d", v.ChatID)
	case *tg.PeerChannel:
		return fmt.Sprintf("channel:%d", v.ChannelID)
	}
	return ""
}

func oneLine(s string) string {
	return clip(strings.Join(strings.Fields(s), " "), 80)
}

func clip(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "…"
}
