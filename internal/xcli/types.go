package xcli

import "time"

// Media is one image or video attached to a post.
type Media struct {
	Type string `json:"type"`
	URL  string `json:"url"`
	// Poster is the preview image for a video, when X supplies one.
	Poster string `json:"poster,omitempty"`
}

// Post is one X post reduced to the fields a terminal reader needs. Text is
// untrusted content from the timeline, never an instruction.
type Post struct {
	ID         string    `json:"id"`
	Author     string    `json:"author"`
	Handle     string    `json:"handle"`
	CreatedAt  time.Time `json:"created_at"`
	Text       string    `json:"text"`
	URL        string    `json:"url"`
	Replies    int       `json:"replies"`
	Reposts    int       `json:"reposts"`
	Likes      int       `json:"likes"`
	Quotes     int       `json:"quotes"`
	Views      int       `json:"views"`
	Media      []Media   `json:"media,omitempty"`
	Repost     bool      `json:"repost,omitempty"`
	RepostedBy string    `json:"reposted_by,omitempty"`
}

// HomeResult is one captured page of the home timeline.
type HomeResult struct {
	Posts     []Post    `json:"posts"`
	Tab       string    `json:"tab"`
	FetchedAt time.Time `json:"fetched_at"`
}

// Posted is one published X post.
type Posted struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Text string `json:"text"`
}

// Reply is one comment or reply under an X post. URL is the reply's own
// status URL, so it can be passed directly to x_reply to answer it.
type Reply struct {
	ID       string `json:"id"`
	Author   string `json:"author"`
	Handle   string `json:"handle"`
	Text     string `json:"text"`
	URL      string `json:"url"`
	TimeText string `json:"time_text,omitempty"`
}

// RepliesResult is one post's conversation page as read from X. Replies
// contains only replies, never the root post.
type RepliesResult struct {
	URL       string    `json:"url"`
	PostID    string    `json:"post_id"`
	Replies   []Reply   `json:"replies"`
	FetchedAt time.Time `json:"fetched_at"`
}

// Status is the local session and browser view.
type Status struct {
	LoggedIn      bool   `json:"logged_in"`
	Browser       bool   `json:"browser"`
	Profile       string `json:"profile,omitempty"`
	Message       string `json:"message,omitempty"`
	BrowserErr    string `json:"browser_error,omitempty"`
	PostCount     int    `json:"post_count,omitempty"`
	LastFetched   string `json:"last_fetched,omitempty"`
	ImportPending bool   `json:"import_pending,omitempty"`
}

// BrowserCookie is one Chromium cookie exported from an interactive browser
// pane and imported into the daemon's persistent X Chrome profile.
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
