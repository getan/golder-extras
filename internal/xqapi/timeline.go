package xqapi

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Status is one 雪球动态 (a post). The feed and the write calls are the parts
// of Xueqiu that have no official API; these endpoints are what its web client
// uses, so they can change without notice.
type Status struct {
	ID        int64  `json:"id"`
	Text      string `json:"text"`
	CreatedAt int64  `json:"created_at"`
	UserID    int64  `json:"user_id"`
	UserName  string `json:"user_name"`
	Likes     int    `json:"likes"`
	Replies   int    `json:"replies"`
	Retweets  int    `json:"retweets"`
}

type wireStatus struct {
	ID           int64  `json:"id"`
	Text         string `json:"text"`
	Description  string `json:"description"`
	CreatedAt    int64  `json:"created_at"`
	LikeCount    int    `json:"like_count"`
	ReplyCount   int    `json:"reply_count"`
	RetweetCount int    `json:"retweet_count"`
	User         struct {
		ID         int64  `json:"id"`
		ScreenName string `json:"screen_name"`
	} `json:"user"`
}

func statusFrom(w wireStatus) Status {
	text := w.Text
	if text == "" {
		text = w.Description
	}
	return Status{
		ID: w.ID, Text: CleanPostText(text), CreatedAt: w.CreatedAt,
		UserID: w.User.ID, UserName: w.User.ScreenName,
		Likes: w.LikeCount, Replies: w.ReplyCount, Retweets: w.RetweetCount,
	}
}

var postTag = regexp.MustCompile(`<[^>]+>`)

// CleanPostText makes a post readable in a terminal. Xueqiu stores posts as
// HTML fragments: without this, the reader showed literal "<br/>" between
// paragraphs and "&amp;" instead of "&".
func CleanPostText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = regexp.MustCompile(`(?i)<br\s*/?>`).ReplaceAllString(s, "\n")
	s = regexp.MustCompile(`(?i)</p>`).ReplaceAllString(s, "\n")
	s = postTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	return strings.TrimSpace(s)
}

// FeedPage is one page of a dynamic feed. NextMaxID is the cursor the web
// client sends back as max_id; zero means the feed is exhausted. A caller that
// keeps loading has to pass the previous page's NextMaxID, not an offset.
type FeedPage struct {
	Statuses  []Status `json:"statuses"`
	NextMaxID int64    `json:"next_max_id"`
}

// HotTimeline returns the first page of 热门动态 (anonymous-friendly).
func (c *Client) HotTimeline(ctx context.Context, limit int) ([]Status, error) {
	page, err := c.HotTimelinePage(ctx, limit, 0)
	return page.Statuses, err
}

// HotTimelinePage returns one page of 热门动态. maxID is the previous page's
// NextMaxID; zero asks for the first page.
func (c *Client) HotTimelinePage(ctx context.Context, limit int, maxID int64) (FeedPage, error) {
	if limit <= 0 || limit > 50 {
		limit = 15
	}
	max := "-1"
	if maxID > 0 {
		max = strconv.FormatInt(maxID, 10)
	}
	endpoint := "https://xueqiu.com/statuses/hot/listV2.json?since_id=-1&max_id=" + max +
		"&size=" + strconv.Itoa(limit)
	var w struct {
		Items []struct {
			OriginalStatus wireStatus `json:"original_status"`
		} `json:"items"`
		NextMaxID int64 `json:"next_max_id"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return FeedPage{}, err
	}
	out := make([]Status, 0, len(w.Items))
	for _, it := range w.Items {
		if it.OriginalStatus.ID != 0 {
			out = append(out, statusFrom(it.OriginalStatus))
		}
	}
	return FeedPage{Statuses: out, NextMaxID: w.NextMaxID}, nil
}

// FollowingTimeline returns the first page of 关注的人的动态.
func (c *Client) FollowingTimeline(ctx context.Context, limit int) ([]Status, error) {
	page, err := c.FollowingTimelinePage(ctx, limit, 0)
	return page.Statuses, err
}

// FollowingTimelinePage returns one page of 关注的人的动态.
//
// The old /statuses/following_timeline.json now answers 404. The web client's
// 关注 tab is /v4/statuses/home_timeline.json with source=股票微博; without
// that parameter the same endpoint returns announcements for the stocks in
// 自选 (微软, 纳指ETF, …), which is a different feed and was what the tab
// showed before.
func (c *Client) FollowingTimelinePage(ctx context.Context, limit int, maxID int64) (FeedPage, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	endpoint := "https://xueqiu.com/v4/statuses/home_timeline.json?count=" + strconv.Itoa(limit) +
		"&source=" + url.QueryEscape("股票微博")
	if maxID > 0 {
		endpoint += "&max_id=" + strconv.FormatInt(maxID, 10)
	}
	var w struct {
		Home      []wireStatus `json:"home_timeline"`
		Statuses  []wireStatus `json:"statuses"`
		List      []wireStatus `json:"list"`
		NextMaxID int64        `json:"next_max_id"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return FeedPage{}, err
	}
	raw := w.Home
	if len(raw) == 0 {
		raw = w.Statuses
	}
	if len(raw) == 0 {
		raw = w.List
	}
	out := make([]Status, 0, len(raw))
	for _, s := range raw {
		out = append(out, statusFrom(s))
	}
	return FeedPage{Statuses: out, NextMaxID: w.NextMaxID}, nil
}

// UserTimeline returns one person's dynamic feed by user id.
func (c *Client) UserTimeline(ctx context.Context, userID int64, limit int) ([]Status, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("xueqiu: user id is required")
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	endpoint := fmt.Sprintf(
		"https://xueqiu.com/v4/statuses/user_timeline.json?user_id=%d&page=1&count=%d", userID, limit)
	var w struct {
		Statuses []wireStatus `json:"statuses"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return nil, err
	}
	out := make([]Status, 0, len(w.Statuses))
	for _, s := range w.Statuses {
		out = append(out, statusFrom(s))
	}
	return out, nil
}

// StatusByID fetches one post with its full text.
//
// The feed endpoints only ship a provider summary (a long post ends with " …"
// after roughly 140 characters), and /statuses/show.json answers 400016 even
// for a valid session. The full body is server-rendered into the post page as
// `SNOWMAN_STATUS = {…}` next to the visible article, so that page is the
// source. It needs the author's user id as well as the status id, which is why
// the caller passes both.
func (c *Client) StatusByID(ctx context.Context, userID, id int64) (Status, error) {
	if id <= 0 || userID <= 0 {
		return Status{}, fmt.Errorf("xueqiu: user id and status id are required")
	}
	page, err := c.DoText(ctx, fmt.Sprintf("https://xueqiu.com/%d/%d", userID, id))
	if err != nil {
		return Status{}, err
	}
	embedded, err := embeddedStatus(page)
	if err != nil {
		return Status{}, err
	}
	var w wireStatus
	if err := json.Unmarshal(embedded, &w); err != nil {
		return Status{}, fmt.Errorf("xueqiu: decode status page: %w", err)
	}
	if w.ID == 0 {
		return Status{}, fmt.Errorf("xueqiu: status %d not found on its page", id)
	}
	if w.User.ID == 0 {
		w.User.ID = userID
	}
	return statusFrom(w), nil
}

// embeddedStatus returns the JSON object the post page assigns to
// SNOWMAN_STATUS. The assignment ends at `};` followed by the closing script
// tag; a non-greedy match would truncate at the first brace pair inside the
// object, so the scan balances braces instead of trusting a regexp.
func embeddedStatus(page string) ([]byte, error) {
	const marker = "SNOWMAN_STATUS"
	i := strings.Index(page, marker)
	if i < 0 {
		return nil, fmt.Errorf("xueqiu: post page has no embedded status")
	}
	start := strings.IndexByte(page[i:], '{')
	if start < 0 {
		return nil, fmt.Errorf("xueqiu: embedded status has no object")
	}
	start += i
	depth, inString, escaped := 0, false, false
	for j := start; j < len(page); j++ {
		ch := page[j]
		if inString {
			switch {
			case escaped:
				escaped = false
			case ch == '\\':
				escaped = true
			case ch == '"':
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return []byte(page[start : j+1]), nil
			}
		}
	}
	return nil, fmt.Errorf("xueqiu: embedded status is not closed")
}

// Post publishes one 动态 as the signed-in account. This is a remote write:
// callers must put it behind the confirmation gate, never call it directly
// from a model's request.
func (c *Client) Post(ctx context.Context, text string) (Status, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Status{}, fmt.Errorf("xueqiu: post text is empty")
	}
	if len([]rune(text)) > 2000 {
		return Status{}, fmt.Errorf("xueqiu: post is longer than 2000 characters")
	}
	form := url.Values{"status": {text}}
	var w wireStatus
	if err := c.Do(ctx, "POST", "https://xueqiu.com/statuses/update.json", form, &w); err != nil {
		return Status{}, err
	}
	return statusFrom(w), nil
}

// Comment replies to one status.
func (c *Client) Comment(ctx context.Context, statusID int64, text string) error {
	if statusID <= 0 {
		return fmt.Errorf("xueqiu: status id is required")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("xueqiu: comment text is empty")
	}
	form := url.Values{"id": {strconv.FormatInt(statusID, 10)}, "comment": {text}}
	return c.Do(ctx, "POST", "https://xueqiu.com/statuses/comment.json", form, nil)
}

// Like marks one status as liked. It is idempotent on the provider side, unlike
// posting, which is why the gate records it as a separate kind.
func (c *Client) Like(ctx context.Context, statusID int64) error {
	if statusID <= 0 {
		return fmt.Errorf("xueqiu: status id is required")
	}
	form := url.Values{"id": {strconv.FormatInt(statusID, 10)}}
	return c.Do(ctx, "POST", "https://xueqiu.com/statuses/like.json", form, nil)
}

// FormatAgo renders a timestamp the way a feed shows it.
func FormatAgo(ts int64) string {
	if ts <= 0 {
		return ""
	}
	d := time.Since(time.UnixMilli(ts))
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d小时前", int(d.Hours()))
	default:
		return time.UnixMilli(ts).Format("01-02 15:04")
	}
}
