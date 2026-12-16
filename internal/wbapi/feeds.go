package wbapi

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

// Status is one weibo post as the feeds deliver it.
type Status struct {
	ID        int64  `json:"id"`
	Text      string `json:"text"`
	CreatedAt string `json:"created_at"`
	UserID    int64  `json:"user_id"`
	UserName  string `json:"user_name"`
	Likes     int    `json:"likes"`
	Comments  int    `json:"comments"`
	Reposts   int    `json:"reposts"`
}

// FeedPage is one page of a feed plus the cursor for the next one.
type FeedPage struct {
	Statuses  []Status `json:"statuses"`
	NextMaxID int64    `json:"next_max_id"`
}

// HotWord is one row of 热搜.
type HotWord struct {
	Rank  int    `json:"rank"`
	Word  string `json:"word"`
	Heat  int64  `json:"heat"`
	Label string `json:"label,omitempty"`
}

type wireStatus struct {
	ID       int64  `json:"id"`
	IDStr    string `json:"idstr"`
	Created  string `json:"created_at"`
	Text     string `json:"text"`
	TextRaw  string `json:"text_raw"`
	Likes    int    `json:"attitudes_count"`
	Comments int    `json:"comments_count"`
	Reposts  int    `json:"reposts_count"`
	User     struct {
		ID         int64  `json:"id"`
		ScreenName string `json:"screen_name"`
	} `json:"user"`
}

var tagRE = regexp.MustCompile(`<[^>]+>`)

// CleanText turns weibo's HTML fragment into terminal text. Links become
// their label only, entities are decoded, and <br> becomes a newline.
func CleanText(s string) string {
	s = regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`(?i)</p>`).ReplaceAllString(s, "\n")
	s = tagRE.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(s)
}

func statusFrom(w wireStatus) Status {
	text := w.TextRaw
	if text == "" {
		text = w.Text
	}
	id := w.ID
	if id == 0 {
		id, _ = strconv.ParseInt(w.IDStr, 10, 64)
	}
	return Status{
		ID: id, Text: CleanText(text), CreatedAt: w.Created,
		UserID: w.User.ID, UserName: w.User.ScreenName,
		Likes: w.Likes, Comments: w.Comments, Reposts: w.Reposts,
	}
}

// FormatAgo renders weibo's created_at as a relative time. The value is the
// fixed English layout the API returns; an unparseable string is shown as-is.
func FormatAgo(created string) string {
	t, err := time.Parse("Mon Jan 02 15:04:05 -0700 2006", created)
	if err != nil {
		return created
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d小时前", int(d.Hours()))
	default:
		return t.Format("01-02 15:04")
	}
}

// HotTimelinePage returns one page of 推荐. This is the feed the home page
// shows first (group_id 102803). An anonymous visitor session can read it.
//
// Paging is by page number, not by max_id: the endpoint accepts `page` and
// returns a different slice per page (verified 1/2/3), while max_id stays at
// 0 for every request. FeedPage.NextMaxID therefore carries the next page
// number here; an empty page is what ends the feed.
func (c *Client) HotTimelinePage(ctx context.Context, count int, page int64) (FeedPage, error) {
	if count <= 0 || count > 50 {
		count = 20
	}
	if page < 1 {
		page = 1
	}
	q := url.Values{
		"since_id":    {"0"},
		"refresh":     {"0"},
		"group_id":    {"102803"},
		"containerid": {"102803"},
		"extparam":    {"discover|new_feed"},
		"max_id":      {"0"},
		"page":        {strconv.FormatInt(page, 10)},
		"count":       {strconv.Itoa(count)},
	}
	var w struct {
		Statuses []wireStatus `json:"statuses"`
	}
	if err := c.Do(ctx, "GET", webBase+"/ajax/feed/hottimeline?"+q.Encode(), nil, &w); err != nil {
		return FeedPage{}, err
	}
	out := make([]Status, 0, len(w.Statuses))
	for _, s := range w.Statuses {
		if s.ID != 0 || s.IDStr != "" {
			out = append(out, statusFrom(s))
		}
	}
	next := int64(0)
	if len(out) > 0 {
		next = page + 1
	}
	return FeedPage{Statuses: out, NextMaxID: next}, nil
}

// HotSearch returns the 热搜榜单, which needs no session at all.
func (c *Client) HotSearch(ctx context.Context) ([]HotWord, error) {
	var w struct {
		Data struct {
			Realtime []struct {
				Word      string `json:"word"`
				Note      string `json:"note"`
				Num       int64  `json:"num"`
				LabelName string `json:"label_name"`
			} `json:"realtime"`
		} `json:"data"`
	}
	if err := c.Do(ctx, "GET", webBase+"/ajax/side/hotSearch", nil, &w); err != nil {
		return nil, err
	}
	out := make([]HotWord, 0, len(w.Data.Realtime))
	for i, h := range w.Data.Realtime {
		if h.Word == "" {
			continue
		}
		out = append(out, HotWord{Rank: i + 1, Word: h.Word, Heat: h.Num, Label: h.LabelName})
	}
	return out, nil
}

// VerifyLogin asks the profile endpoint who the stored session is. It returns
// the account and whether the session is personal (as opposed to a visitor).
func (c *Client) VerifyLogin(ctx context.Context) Account {
	var w struct {
		OK   *int `json:"ok"`
		Data struct {
			User struct {
				ID         int64  `json:"id"`
				IDStr      string `json:"idstr"`
				ScreenName string `json:"screen_name"`
			} `json:"user"`
		} `json:"data"`
	}
	// Send the raw browser header: the jar re-serialises SUB with commas as
	// SUB="a,b", and weibo.com then treats the session as a visitor.
	body, err := c.rawWithCookie(ctx, http.MethodGet, webBase+"/ajax/profile/info", nil, c.verifyCookie())
	if err != nil {
		return Account{}
	}
	if err := json.Unmarshal(body, &w); err != nil || (w.OK != nil && *w.OK == 0) || w.Data.User.ID == 0 {
		return Account{}
	}
	id := w.Data.User.IDStr
	if id == "" {
		id = strconv.FormatInt(w.Data.User.ID, 10)
	}
	return Account{LoggedIn: true, UserID: id, Name: w.Data.User.ScreenName}
}
