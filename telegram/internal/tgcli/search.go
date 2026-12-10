package tgcli

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/gotd/td/tg"
)

// SearchHit is one matching message with enough context to decide whether to
// open it: which chat it came from, who said it, and when.
type SearchHit struct {
	ChatID    int64  `json:"chat_id"`
	ChatName  string `json:"chat_name,omitempty"`
	MessageID int    `json:"message_id"`
	Date      int    `json:"date"`
	Out       bool   `json:"out"`
	Sender    string `json:"sender,omitempty"`
	Text      string `json:"text,omitempty"`
	Media     *Media `json:"media,omitempty"`
}

// maxSearchRunes bounds one hit's text. A search result is a pointer to a
// message, not a copy of the conversation; the full text is one read away.
const maxSearchRunes = 400

// searchInChat finds messages containing q in one chat, newest first.
//
// An empty query with a chat is deliberately not a "list everything" shortcut:
// read already does that, and a search with no terms would return the tail of
// the history under a misleading name.
func searchInChat(ctx context.Context, api *tg.Client, chatID int64, q string, limit int) ([]SearchHit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, fmt.Errorf("search needs a non-empty query")
	}
	limit = clampLimit(limit, 20, 100)
	target, err := resolveChat(ctx, api, chatID)
	if err != nil {
		return nil, err
	}
	res, err := api.MessagesSearch(ctx, &tg.MessagesSearchRequest{
		Peer: target.peer, Q: q, Filter: &tg.InputMessagesFilterEmpty{}, Limit: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	hits := hitsFromMessages(res, map[int64]string{chatID: target.Title})
	// The API answers newest first; a reader scans a result list from the
	// oldest hit to the newest, the same order the chat itself reads in.
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].MessageID < hits[j].MessageID })
	return hits, nil
}

// searchGlobal searches across every chat the account can read. Global search
// returns messages from several chats at once, so the result carries the origin
// of each hit; without it a hit is unusable.
func searchGlobal(ctx context.Context, api *tg.Client, q string, limit int) ([]SearchHit, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, fmt.Errorf("search needs a non-empty query")
	}
	limit = clampLimit(limit, 20, 100)
	res, err := api.MessagesSearchGlobal(ctx, &tg.MessagesSearchGlobalRequest{
		Q: q, Filter: &tg.InputMessagesFilterEmpty{}, Limit: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("global search: %w", err)
	}
	names, err := chatNames(ctx, api)
	if err != nil {
		// The names are presentation, not identity: a failed listing must not
		// turn a successful search into an error.
		names = map[int64]string{}
	}
	return hitsFromMessages(res, names), nil
}

// hitsFromMessages flattens whichever result envelope the server used.
func hitsFromMessages(res tg.MessagesMessagesClass, names map[int64]string) []SearchHit {
	var raw []tg.MessageClass
	switch m := res.(type) {
	case *tg.MessagesMessages:
		raw = m.Messages
	case *tg.MessagesMessagesSlice:
		raw = m.Messages
	case *tg.MessagesChannelMessages:
		raw = m.Messages
	default:
		return nil
	}
	out := make([]SearchHit, 0, len(raw))
	for _, mc := range raw {
		msg, ok := mc.(*tg.Message)
		if !ok {
			continue
		}
		hit := SearchHit{MessageID: msg.ID, Date: msg.Date, Out: msg.Out,
			Sender: peerLabel(msg.FromID), Text: clip(msg.Message, maxSearchRunes)}
		if id, ok := peerID(msg.PeerID); ok {
			hit.ChatID = id
			hit.ChatName = names[id]
		}
		if ref := mediaRefOf(msg); ref.Kind != MediaNone {
			hit.Media = &Media{Kind: ref.Kind, Name: ref.Name, MIME: ref.MIME,
				Size: ref.Size, Duration: ref.Duration}
		}
		if hit.Text == "" && hit.Media == nil {
			continue
		}
		out = append(out, hit)
	}
	return out
}

// chatNames maps ids to display titles for search results. It reads one page of
// dialogs, which covers every chat an account is likely to get a global hit in;
// a hit outside that page simply carries its id.
func chatNames(ctx context.Context, api *tg.Client) (map[int64]string, error) {
	chats, err := listChats(ctx, api, 100)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(chats))
	for _, c := range chats {
		names[c.ID] = c.Title
	}
	return names, nil
}

func peerID(p tg.PeerClass) (int64, bool) {
	switch v := p.(type) {
	case *tg.PeerUser:
		return v.UserID, true
	case *tg.PeerChat:
		return v.ChatID, true
	case *tg.PeerChannel:
		return v.ChannelID, true
	}
	return 0, false
}

// clampLimit applies the range every list-style call shares: a caller may ask
// for less, never for an unbounded page.
func clampLimit(v, fallback, max int) int {
	if v <= 0 {
		return fallback
	}
	if v > max {
		return max
	}
	return v
}
