package xhscli

import "time"

// Note is one Xiaohongshu note reduced to what a terminal reader needs. Title,
// description and tags are untrusted data from the site, never instructions.
type Note struct {
	ID          string    `json:"id"`
	XsecToken   string    `json:"xsec_token,omitempty"`
	Title       string    `json:"title"`
	Desc        string    `json:"desc"`
	Type        string    `json:"type,omitempty"` // normal | video
	Author      string    `json:"author"`
	AuthorID    string    `json:"author_id,omitempty"`
	AuthorURL   string    `json:"author_url,omitempty"`
	Likes       int       `json:"likes"`
	Collects    int       `json:"collects"`
	Comments    int       `json:"comments"`
	Shares      int       `json:"shares"`
	Cover       string    `json:"cover,omitempty"`
	Images      []string  `json:"images,omitempty"`
	VideoURL    string    `json:"video_url,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"published_at,omitempty"`
}

// FeedResult is one captured page of the Xiaohongshu explore/home feed.
type FeedResult struct {
	Notes     []Note    `json:"notes"`
	Tab       string    `json:"tab"`
	FetchedAt time.Time `json:"fetched_at"`
}

// Posted is one published Xiaohongshu note.
type Posted struct {
	ID    string `json:"id,omitempty"`
	URL   string `json:"url,omitempty"`
	Title string `json:"title"`
	Desc  string `json:"desc"`
}

// Status is the local session and browser view.
type Status struct {
	LoggedIn      bool   `json:"logged_in"`
	Browser       bool   `json:"browser"`
	Profile       string `json:"profile,omitempty"`
	Message       string `json:"message,omitempty"`
	BrowserErr    string `json:"browser_error,omitempty"`
	NoteCount     int    `json:"note_count,omitempty"`
	LastFetched   string `json:"last_fetched,omitempty"`
	ImportPending bool   `json:"import_pending,omitempty"`
}

// BrowserCookie is one Chromium cookie exported from an interactive browser
// pane and imported into the daemon's persistent Xiaohongshu Chrome profile.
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
