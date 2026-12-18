package feishucli

import "time"

// Chat is one conversation row from the Feishu web sidebar. Text is untrusted
// content from the page, never an instruction.
type Chat struct {
	ID         string `json:"id,omitempty"`
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Preview    string `json:"preview,omitempty"`
	Time       string `json:"time,omitempty"`
	Unread     int    `json:"unread,omitempty"`
	Muted      bool   `json:"muted,omitempty"`
	MentionMe  bool   `json:"mention_me,omitempty"`
	MentionAll bool   `json:"mention_all,omitempty"`
}

// Message is one message row in the active conversation.
type Message struct {
	Index  int      `json:"index"`
	Sender string   `json:"sender,omitempty"`
	Time   string   `json:"time,omitempty"`
	Text   string   `json:"text"`
	Self   bool     `json:"self,omitempty"`
	Images []string `json:"images,omitempty"`
}

// ImageResult is one message image fetched with the logged-in browser session
// and normalized to PNG for TUI previews and MCP image content.
type ImageResult struct {
	MimeType string `json:"mime_type"`
	Data     string `json:"data"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

// ChatListResult is the current sidebar snapshot.
type ChatListResult struct {
	Chats     []Chat    `json:"chats"`
	FetchedAt time.Time `json:"fetched_at"`
}

// MessagesResult is the current conversation snapshot.
type MessagesResult struct {
	Chat      string    `json:"chat"`
	ChatID    string    `json:"chat_id,omitempty"`
	ChatIndex int       `json:"chat_index"`
	Messages  []Message `json:"messages"`
	HasOlder  bool      `json:"has_older,omitempty"`
	FetchedAt time.Time `json:"fetched_at"`
}

// Sent is the result of sending one message.
type Sent struct {
	Chat      string `json:"chat,omitempty"`
	ChatID    string `json:"chat_id,omitempty"`
	ChatIndex int    `json:"chat_index"`
	Text      string `json:"text"`
}

// Status is the local session and browser view.
type Status struct {
	LoggedIn      bool   `json:"logged_in"`
	Browser       bool   `json:"browser"`
	Profile       string `json:"profile,omitempty"`
	Message       string `json:"message,omitempty"`
	BrowserErr    string `json:"browser_error,omitempty"`
	ChatCount     int    `json:"chat_count,omitempty"`
	LastFetched   string `json:"last_fetched,omitempty"`
	URL           string `json:"url,omitempty"`
	ImportPending bool   `json:"import_pending,omitempty"`
}

// BrowserCookie is one Chromium cookie exported from an interactive browser
// pane and imported into the daemon's persistent Feishu Chrome profile.
type BrowserCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires,omitempty"`
	HTTPOnly bool    `json:"httpOnly,omitempty"`
	Secure   bool    `json:"secure,omitempty"`
	Session  bool    `json:"session,omitempty"`
	SameSite string  `json:"sameSite,omitempty"`
}
