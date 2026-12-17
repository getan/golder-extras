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

// Status is the local session and browser view.
type Status struct {
	LoggedIn    bool   `json:"logged_in"`
	Browser     bool   `json:"browser"`
	Profile     string `json:"profile,omitempty"`
	Message     string `json:"message,omitempty"`
	BrowserErr  string `json:"browser_error,omitempty"`
	PostCount   int    `json:"post_count,omitempty"`
	LastFetched string `json:"last_fetched,omitempty"`
}
