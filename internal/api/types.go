package api

// Song is one track, trimmed to what a player shows and needs.
type Song struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Artists  []string `json:"artists,omitempty"`
	Album    string   `json:"album,omitempty"`
	Duration int      `json:"duration_ms,omitempty"`
	PicURL   string   `json:"pic_url,omitempty"`
}

// Playlist is one playlist header.
type Playlist struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	TrackCount int    `json:"track_count"`
	Creator    string `json:"creator,omitempty"`
	PicURL     string `json:"pic_url,omitempty"`
}

// PlayURL is a resolved stream for one song. URL is empty when the account
// cannot play it (copyright, VIP, region), which is a normal answer rather than
// an error.
type PlayURL struct {
	URL      string `json:"url,omitempty"`
	Bitrate  int    `json:"bitrate,omitempty"`
	Size     int64  `json:"size,omitempty"`
	Type     string `json:"type,omitempty"`
	Duration int    `json:"duration_ms,omitempty"`
}

// Account is the login status, as answered by the provider.
type Account struct {
	LoggedIn bool   `json:"logged_in"`
	UserID   int64  `json:"user_id,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	// Error records a check that could not be completed. LoggedIn stays what it
	// was when the session was known to exist, so a transient network failure
	// does not silently read as "signed out"; the message says what happened.
	Error string `json:"error,omitempty"`
}

// wire types mirror the server's JSON. Only the fields used are declared; the
// server sends many more and unknown fields are ignored.
type wireSearch struct {
	Result struct {
		Songs []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			DT   int    `json:"dt"`
			AL   struct {
				Name   string `json:"name"`
				PicURL string `json:"picUrl"`
			} `json:"al"`
			AR []struct {
				Name string `json:"name"`
			} `json:"ar"`
		} `json:"songs"`
	} `json:"result"`
}

type wirePlaylistDetail struct {
	Playlist struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		TrackCount  int    `json:"trackCount"`
		CoverImgURL string `json:"coverImgUrl"`
		Creator     struct {
			Nickname string `json:"nickname"`
		} `json:"creator"`
		Tracks []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			DT   int    `json:"dt"`
			AL   struct {
				Name   string `json:"name"`
				PicURL string `json:"picUrl"`
			} `json:"al"`
			AR []struct {
				Name string `json:"name"`
			} `json:"ar"`
		} `json:"tracks"`
	} `json:"playlist"`
}

type wireSongURL struct {
	Data []struct {
		ID   int64  `json:"id"`
		URL  string `json:"url"`
		BR   int    `json:"br"`
		Size int64  `json:"size"`
		Type string `json:"type"`
	} `json:"data"`
}

type wireSongDetail struct {
	Songs []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		DT   int    `json:"dt"`
		AL   struct {
			Name   string `json:"name"`
			PicURL string `json:"picUrl"`
		} `json:"al"`
		AR []struct {
			Name string `json:"name"`
		} `json:"ar"`
	} `json:"songs"`
}

// wirePersonalFM is the personal-FM batch. The provider has shipped two shapes
// over the years, so both field sets are declared and the parser prefers the
// newer one.
type wirePersonalFM struct {
	Data []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Duration int    `json:"duration"`
		DT       int    `json:"dt"`
		Artists  []struct {
			Name string `json:"name"`
		} `json:"artists"`
		AR []struct {
			Name string `json:"name"`
		} `json:"ar"`
		Album struct {
			Name   string `json:"name"`
			PicURL string `json:"picUrl"`
		} `json:"album"`
		AL struct {
			Name   string `json:"name"`
			PicURL string `json:"picUrl"`
		} `json:"al"`
	} `json:"data"`
}
