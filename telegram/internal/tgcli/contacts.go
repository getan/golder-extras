package tgcli

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/gotd/td/tg"
)

// Contact is one person in the account's address book, or one user hit from a
// contact search. Phone is empty when the other side hides it; Telegram omits
// the field rather than returning a partial number.
type Contact struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
	Phone    string `json:"phone,omitempty"`
	Mutual   bool   `json:"mutual,omitempty"`
}

// contactSearchResult is the answer to a contact search: people first, then the
// groups and channels the same query matched.
type contactSearchResult struct {
	Users []Contact `json:"users"`
	Chats []Chat    `json:"chats,omitempty"`
}

// listContacts returns the saved address book sorted by name. Telegram answers
// with the whole book in one call; limit keeps a large one from flooding a
// model's context.
func listContacts(ctx context.Context, api *tg.Client, limit int) ([]Contact, error) {
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	contacts, users, err := fetchContacts(ctx, api)
	if err != nil {
		return nil, err
	}
	byID := userMap(users)
	out := make([]Contact, 0, len(contacts))
	for _, c := range contacts {
		if u, ok := byID[c.UserID]; ok {
			out = append(out, contactFromUser(u, c.Mutual))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// fetchContacts is the raw address book: the contact entries and the users they
// refer to. An unchanged/hash-miss answer is a normal empty result.
func fetchContacts(ctx context.Context, api *tg.Client) ([]tg.Contact, []tg.UserClass, error) {
	res, err := api.ContactsGetContacts(ctx, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("list contacts: %w", err)
	}
	full, ok := res.(*tg.ContactsContacts)
	if !ok {
		return nil, nil, nil
	}
	return full.Contacts, full.Users, nil
}

// findContact resolves one user id inside the address book, which is how a
// contact you have never opened a dialog with becomes addressable: the dialog
// pages do not know it, but the address book carries its access hash.
func findContact(ctx context.Context, api *tg.Client, userID int64) (Chat, error) {
	contacts, users, err := fetchContacts(ctx, api)
	if err != nil {
		return Chat{}, err
	}
	byID := userMap(users)
	for _, c := range contacts {
		if c.UserID != userID {
			continue
		}
		if u, ok := byID[userID]; ok {
			return chatFromUser(u), nil
		}
	}
	return Chat{}, fmt.Errorf("user %d is not in the contacts", userID)
}

// searchContacts searches people, groups and channels by name or username.
func searchContacts(ctx context.Context, api *tg.Client, query string, limit int) (contactSearchResult, error) {
	query = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(query), "@"))
	if query == "" {
		return contactSearchResult{}, fmt.Errorf("search query is empty")
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	res, err := api.ContactsSearch(ctx, &tg.ContactsSearchRequest{Q: query, Limit: limit})
	if err != nil {
		return contactSearchResult{}, fmt.Errorf("search contacts: %w", err)
	}
	byID := userMap(res.Users)
	out := contactSearchResult{}
	seen := make(map[int64]bool)
	// MyResults are the people this account interacts with most; putting them
	// first is why the server sends them separately.
	for _, p := range append(append([]tg.PeerClass{}, res.MyResults...), res.Results...) {
		peer, ok := p.(*tg.PeerUser)
		if !ok || seen[peer.UserID] {
			continue
		}
		if u, ok := byID[peer.UserID]; ok {
			seen[peer.UserID] = true
			out.Users = append(out.Users, contactFromUser(u, false))
		}
	}
	for _, c := range res.Chats {
		if chat, ok := chatFromChatClass(c); ok {
			out.Chats = append(out.Chats, chat)
		}
	}
	return out, nil
}

// resolveUsername turns @name into an addressable peer, which is how a person
// starts a conversation with someone who is neither a contact nor a dialog.
func resolveUsername(ctx context.Context, api *tg.Client, username string) (Chat, error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	if username == "" {
		return Chat{}, fmt.Errorf("username is required")
	}
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
	if err != nil {
		return Chat{}, fmt.Errorf("resolve @%s: %w", username, err)
	}
	byUser := userMap(res.Users)
	byChat := chatMap(res.Chats)
	if chat, ok := chatFromPeer(res.Peer, byUser, byChat); ok {
		return chat, nil
	}
	return Chat{}, fmt.Errorf("@%s resolved to a peer this client cannot address", username)
}

func contactFromUser(u *tg.User, mutual bool) Contact {
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name == "" {
		name = u.Username
	}
	if name == "" {
		name = fmt.Sprintf("user:%d", u.ID)
	}
	return Contact{ID: u.ID, Name: name, Username: u.Username, Phone: u.Phone, Mutual: mutual}
}

func chatFromUser(u *tg.User) Chat {
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name == "" {
		name = u.Username
	}
	return Chat{ID: u.ID, Kind: "user", Title: name, Username: u.Username,
		peer: &tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash}}
}

func chatFromChatClass(c tg.ChatClass) (Chat, bool) {
	switch v := c.(type) {
	case *tg.Chat:
		return Chat{ID: v.ID, Kind: "chat", Title: v.Title,
			peer: &tg.InputPeerChat{ChatID: v.ID}}, true
	case *tg.Channel:
		return Chat{ID: v.ID, Kind: "channel", Title: v.Title, Username: v.Username,
			peer: &tg.InputPeerChannel{ChannelID: v.ID, AccessHash: v.AccessHash}}, true
	}
	return Chat{}, false
}

func userMap(users []tg.UserClass) map[int64]*tg.User {
	out := make(map[int64]*tg.User, len(users))
	for _, u := range users {
		if user, ok := u.(*tg.User); ok {
			out[user.ID] = user
		}
	}
	return out
}

func chatMap(chats []tg.ChatClass) map[int64]tg.ChatClass {
	out := make(map[int64]tg.ChatClass, len(chats))
	for _, c := range chats {
		switch v := c.(type) {
		case *tg.Chat:
			out[v.ID] = v
		case *tg.Channel:
			out[v.ID] = v
		}
	}
	return out
}
