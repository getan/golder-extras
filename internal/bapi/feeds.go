package bapi

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Video is one row in a list.
type Video struct {
	ID       string `json:"id"` // BV id
	Cid      int64  `json:"cid,omitempty"`
	Title    string `json:"title"`
	Owner    string `json:"owner,omitempty"`
	Cover    string `json:"cover,omitempty"`
	Duration int    `json:"duration"` // seconds
	Views    int64  `json:"views,omitempty"`
	Likes    int64  `json:"likes,omitempty"`
	PubDate  int64  `json:"pubdate,omitempty"`
}

// Page is one part of a multi-part video.
type Page struct {
	Cid      int64  `json:"cid"`
	Page     int    `json:"page"`
	Title    string `json:"title"`
	Duration int    `json:"duration"`
}

// VideoDetail is what a play needs: the first part's cid plus the page list.
type VideoDetail struct {
	Video
	Pages []Page `json:"pages"`
	Desc  string `json:"desc,omitempty"`
}

// Stream is a resolved DASH pair ready for mpv.
type Stream struct {
	VideoURL string `json:"video_url"`
	AudioURL string `json:"audio_url"`
	Quality  int    `json:"quality"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Codecs   string `json:"codecs,omitempty"`
}

var tagRE = regexp.MustCompile(`<[^>]*>`)

// CleanText strips the tags the API embeds in titles and descriptions.
func CleanText(s string) string {
	s = html.UnescapeString(tagRE.ReplaceAllString(s, ""))
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(s)
}

// Popular returns the 综合热门 list, which needs no session.
func (c *Client) Popular(ctx context.Context, count int) ([]Video, error) {
	if count <= 0 || count > 50 {
		count = 20
	}
	q := url.Values{"ps": {strconv.Itoa(count)}, "pn": {"1"}}
	var w struct {
		Data struct {
			List []struct {
				Bvid  string          `json:"bvid"`
				Cid   int64           `json:"cid"`
				Title string          `json:"title"`
				Cover string          `json:"pic"`
				Desc  string          `json:"desc"`
				Dur   int             `json:"duration"`
				Pub   int64           `json:"pubdate"`
				Owner json.RawMessage `json:"owner"`
				Stat  struct {
					View int64 `json:"view"`
					Like int64 `json:"like"`
				} `json:"stat"`
			} `json:"list"`
		} `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, c.apiBase+"/x/web-interface/popular?"+q.Encode(), nil, &w); err != nil {
		return nil, err
	}
	out := make([]Video, 0, len(w.Data.List))
	for _, it := range w.Data.List {
		if it.Bvid == "" {
			continue
		}
		out = append(out, Video{
			ID: it.Bvid, Cid: it.Cid, Title: CleanText(it.Title),
			Owner: ownerName(it.Owner), Cover: it.Cover, Duration: it.Dur,
			Views: it.Stat.View, Likes: it.Stat.Like, PubDate: it.Pub,
		})
	}
	return out, nil
}

// Recommend returns one page of the home-page recommendation feed. The rcmd
// endpoint is a fresh stream rather than a fixed page list: each request with
// a higher fresh index answers new items, which is what makes an endless list
// possible.
func (c *Client) Recommend(ctx context.Context, count, page int) ([]Video, error) {
	if count <= 0 || count > 50 {
		count = 20
	}
	if page <= 0 {
		page = 1
	}
	mixin, err := c.WBI(ctx)
	if err != nil {
		return nil, err
	}
	p := strconv.Itoa(page)
	q := Sign(mixin, url.Values{
		"ps":           {strconv.Itoa(count)},
		"fresh_type":   {"4"},
		"feed_version": {"V8"},
		"fresh_idx":    {p},
		"fresh_idx_1h": {p},
		"brush":        {p},
		"homepage_ver": {"1"},
		"screen":       {"1920x1080"},
		"web_location": {"1430650"},
	})
	var w struct {
		Data struct {
			Item []struct {
				Bvid  string `json:"bvid"`
				Cid   int64  `json:"cid"`
				Title string `json:"title"`
				Cover string `json:"pic"`
				Dur   int    `json:"duration"`
				Pub   int64  `json:"pubdate"`
				Owner struct {
					Name string `json:"name"`
				} `json:"owner"`
				Stat struct {
					View int64 `json:"view"`
					Like int64 `json:"like"`
				} `json:"stat"`
			} `json:"item"`
		} `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, c.apiBase+"/x/web-interface/wbi/index/top/feed/rcmd?"+q.Encode(), nil, &w); err != nil {
		return nil, err
	}
	out := make([]Video, 0, len(w.Data.Item))
	for _, it := range w.Data.Item {
		if it.Bvid == "" {
			continue
		}
		out = append(out, Video{
			ID: it.Bvid, Cid: it.Cid, Title: CleanText(it.Title),
			Owner: it.Owner.Name, Cover: it.Cover, Duration: it.Dur,
			Views: it.Stat.View, Likes: it.Stat.Like, PubDate: it.Pub,
		})
	}
	return out, nil
}

// Search finds videos by keyword. The signed search endpoint needs
// search_type=video; without it the API answers -400.
func (c *Client) Search(ctx context.Context, keyword string, count int) ([]Video, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, fmt.Errorf("bilibili: empty search keyword")
	}
	if count <= 0 || count > 50 {
		count = 20
	}
	mixin, err := c.WBI(ctx)
	if err != nil {
		return nil, err
	}
	q := Sign(mixin, url.Values{
		"keyword":     {keyword},
		"search_type": {"video"},
		"page":        {"1"},
		"page_size":   {strconv.Itoa(count)},
	})
	var w struct {
		Data struct {
			Result []struct {
				Bvid   string `json:"bvid"`
				Title  string `json:"title"`
				Cover  string `json:"pic"`
				Desc   string `json:"description"`
				Dur    string `json:"duration"`
				Pub    int64  `json:"pubdate"`
				Author string `json:"author"`
				Play   int64  `json:"play"`
				Like   int64  `json:"like"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, c.apiBase+"/x/web-interface/wbi/search/type?"+q.Encode(), nil, &w); err != nil {
		return nil, err
	}
	out := make([]Video, 0, len(w.Data.Result))
	for _, it := range w.Data.Result {
		if it.Bvid == "" {
			continue
		}
		out = append(out, Video{
			ID: it.Bvid, Title: CleanText(it.Title), Owner: it.Author,
			Cover: it.Cover, Duration: parseClock(it.Dur), Views: it.Play,
			Likes: it.Like, PubDate: it.Pub,
		})
	}
	return out, nil
}

// View loads a video's parts, so a multi-page video plays the right cid.
func (c *Client) View(ctx context.Context, bvid string) (VideoDetail, error) {
	q := url.Values{"bvid": {bvid}}
	var w struct {
		Data struct {
			Bvid  string `json:"bvid"`
			Cid   int64  `json:"cid"`
			Title string `json:"title"`
			Desc  string `json:"desc"`
			Pic   string `json:"pic"`
			Dur   int    `json:"duration"`
			Pub   int64  `json:"pubdate"`
			Owner struct {
				Name string `json:"name"`
			} `json:"owner"`
			Stat struct {
				View int64 `json:"view"`
				Like int64 `json:"like"`
			} `json:"stat"`
			Pages []struct {
				Cid      int64  `json:"cid"`
				Page     int    `json:"page"`
				Part     string `json:"part"`
				Duration int    `json:"duration"`
			} `json:"pages"`
		} `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, c.apiBase+"/x/web-interface/view?"+q.Encode(), nil, &w); err != nil {
		return VideoDetail{}, err
	}
	d := VideoDetail{
		Video: Video{ID: w.Data.Bvid, Cid: w.Data.Cid, Title: CleanText(w.Data.Title),
			Owner: w.Data.Owner.Name, Cover: w.Data.Pic, Duration: w.Data.Dur,
			Views: w.Data.Stat.View, Likes: w.Data.Stat.Like, PubDate: w.Data.Pub},
		Desc: CleanText(w.Data.Desc),
	}
	for _, p := range w.Data.Pages {
		d.Pages = append(d.Pages, Page{Cid: p.Cid, Page: p.Page, Title: p.Part, Duration: p.Duration})
	}
	return d, nil
}

// Quality codes the provider understands: 16=360P, 32=480P, 64=720P, 80=1080P.
const (
	QN360P  = 16
	QN480P  = 32
	QN720P  = 64
	QN1080P = 80
)

// PreferredQN is the quality to ask for given the session: 1080P when a
// personal session is present, 480P for a visitor.
//
// The choice is only a request. Without SESSDATA the provider silently answers
// 480P anyway, so the returned Stream reports the height that was actually
// delivered rather than the one asked for.
func (c *Client) PreferredQN() int {
	if c.HasSession() {
		return QN1080P
	}
	return QN480P
}

// PlayURL resolves a DASH pair at the best quality the session allows.
func (c *Client) PlayURL(ctx context.Context, bvid string, cid int64) (Stream, error) {
	return c.PlayURLAt(ctx, bvid, cid, c.PreferredQN())
}

// dashVideo is one DASH video entry from playurl.
type dashVideo struct {
	ID      int    `json:"id"`
	BaseURL string `json:"baseUrl"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Codecs  string `json:"codecs"`
}

// pickDashVideo selects a stream no higher than qn, preferring H.264 within
// that quality because mpv handles it everywhere while HEVC can fail on older
// builds. Providers may include several qualities in one DASH response, so the
// list being best-first is not enough: choosing its head would ignore qn.
func pickDashVideo(videos []dashVideo, qn int) dashVideo {
	chosenID := -1
	for _, v := range videos {
		if v.ID <= qn && (chosenID < 0 || v.ID > chosenID) {
			chosenID = v.ID
		}
	}
	if chosenID < 0 {
		// Every stream is above the requested ceiling: keep the lowest one the
		// provider offers instead of the best-first head.
		for i, v := range videos {
			if i == 0 || v.ID < chosenID {
				chosenID = v.ID
			}
		}
	}
	best := videos[0]
	found := false
	for _, v := range videos {
		if v.ID != chosenID {
			continue
		}
		if !found || strings.HasPrefix(v.Codecs, "avc") {
			best = v
			found = true
			if strings.HasPrefix(v.Codecs, "avc") {
				break
			}
		}
	}
	return best
}

// PlayURLAt resolves a DASH pair asking for qn.
func (c *Client) PlayURLAt(ctx context.Context, bvid string, cid int64, qn int) (Stream, error) {
	if qn <= 0 {
		qn = QN480P
	}
	mixin, err := c.WBI(ctx)
	if err != nil {
		return Stream{}, err
	}
	q := Sign(mixin, url.Values{
		"bvid": {bvid}, "cid": {strconv.FormatInt(cid, 10)},
		"fnval": {"16"}, "fnver": {"0"}, "fourk": {"0"},
		"qn": {strconv.Itoa(qn)},
	})
	var w struct {
		Data struct {
			Quality int `json:"quality"`
			Dash    struct {
				Video []dashVideo `json:"video"`
				Audio []struct {
					ID      int    `json:"id"`
					BaseURL string `json:"baseUrl"`
				} `json:"audio"`
			} `json:"dash"`
		} `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, c.apiBase+"/x/player/playurl?"+q.Encode(), nil, &w); err != nil {
		return Stream{}, err
	}
	d := w.Data.Dash
	if len(d.Video) == 0 {
		return Stream{}, fmt.Errorf("bilibili: no video stream (the video may be region-locked or withdrawn)")
	}
	best := pickDashVideo(d.Video, qn)
	audio := ""
	if len(d.Audio) > 0 {
		audio = d.Audio[0].BaseURL
	}
	return Stream{
		VideoURL: best.BaseURL, AudioURL: audio, Quality: w.Data.Quality,
		Width: best.Width, Height: best.Height, Codecs: best.Codecs,
	}, nil
}

func ownerName(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &obj) == nil && obj.Name != "" {
		return obj.Name
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

// parseClock turns "12:34" or "1:02:03" into seconds.
func parseClock(s string) int {
	parts := strings.Split(strings.TrimSpace(s), ":")
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total
}

// FormatDuration renders seconds as m:ss or h:mm:ss.
func FormatDuration(sec int) string {
	if sec < 0 {
		sec = 0
	}
	h, m, s := sec/3600, (sec%3600)/60, sec%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// FormatAgo renders a unix timestamp the way a list wants it.
func FormatAgo(ts int64) string {
	if ts <= 0 {
		return ""
	}
	d := time.Since(time.Unix(ts, 0))
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d小时前", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d天前", int(d.Hours()/24))
	default:
		return time.Unix(ts, 0).Format("2006-01-02")
	}
}
