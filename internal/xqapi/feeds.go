package xqapi

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// FeedSource names one tab of Xueqiu's home page. They are different feeds,
// not filters: 关注 is the people you follow, 热门 a ranking, 7x24 a news
// wire, and the rest are editorial/recommendation slices. Each answers a
// different JSON shape, which is why they live behind one type.
type FeedSource string

const (
	SourceFollowing FeedSource = "following" // 关注
	SourceHot       FeedSource = "hot"       // 热门
	SourceLive      FeedSource = "live"      // 7x24
	SourceNews      FeedSource = "news"      // 资讯
	SourceFund      FeedSource = "fund"      // 基金
	SourceInvestor  FeedSource = "investor"  // 达人
	SourceETF       FeedSource = "etf"       // ETF
)

// FeedSources is the tab order shown in the TUI's 动态 submenu.
//
// 视频 is deliberately absent: /recommend-proxy/video_push.json answers with
// link cards whose `data` has no text, so the tab rendered rows of empty text.
// A tab that cannot show its content is worse than no tab.
var FeedSources = []FeedSource{
	SourceFollowing, SourceHot, SourceLive, SourceNews,
	SourceFund, SourceInvestor, SourceETF,
}

// ParseFeedSource accepts the English names above and the Chinese labels the
// web page shows, so an agent or a person can use either.
func ParseFeedSource(s string) (FeedSource, error) {
	switch FeedSource(s) {
	case SourceFollowing, SourceHot, SourceLive, SourceNews,
		SourceFund, SourceInvestor, SourceETF:
		return FeedSource(s), nil
	}
	switch s {
	case "关注":
		return SourceFollowing, nil
	case "热门", "":
		return SourceHot, nil
	case "7x24", "实时":
		return SourceLive, nil
	case "资讯", "新闻":
		return SourceNews, nil
	case "基金":
		return SourceFund, nil
	case "达人":
		return SourceInvestor, nil
	case "ETF":
		return SourceETF, nil
	}
	return "", fmt.Errorf("xueqiu: unknown feed source %q", s)
}

// Label is what the TUI prints in the submenu.
func (s FeedSource) Label() string {
	switch s {
	case SourceFollowing:
		return "关注"
	case SourceHot:
		return "热门"
	case SourceLive:
		return "7x24"
	case SourceNews:
		return "资讯"
	case SourceFund:
		return "基金"
	case SourceInvestor:
		return "达人"
	case SourceETF:
		return "ETF"
	}
	return string(s)
}

// NeedsLogin reports whether the source requires a personal session.
func (s FeedSource) NeedsLogin() bool {
	return s == SourceFollowing
}

// FeedPageOf fetches one page of the named source.
//
// Cursors are source-specific: 关注/热门 use a status-id max_id, while the
// recommendation feeds (基金/达人/ETF) page with `page` and only report
// has_next_page. Both are normalized into FeedPage.NextMaxID, so the TUI and
// the MCP tool can treat them the same way.
func (c *Client) FeedPageOf(ctx context.Context, source FeedSource, limit int, cursor int64) (FeedPage, error) {
	switch source {
	case SourceFollowing:
		return c.FollowingTimelinePage(ctx, limit, cursor)
	case SourceHot, "":
		return c.HotTimelinePage(ctx, limit, cursor)
	case SourceLive:
		return c.livePage(ctx, limit, cursor)
	case SourceNews:
		return c.recommendPage(ctx, SourceNews, limit, cursor)
	case SourceFund:
		return c.recommendPage(ctx, SourceFund, limit, cursor)
	case SourceInvestor:
		return c.recommendPage(ctx, SourceInvestor, limit, cursor)
	case SourceETF:
		return c.recommendPage(ctx, SourceETF, limit, cursor)
	}
	return FeedPage{}, fmt.Errorf("xueqiu: unknown feed source %q", source)
}

// livePage reads 7x24. Its items are news flashes: no user, a title-ish text
// and a timestamp, so they are mapped onto Status with an empty user.
func (c *Client) livePage(ctx context.Context, limit int, cursor int64) (FeedPage, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	max := "-1"
	if cursor > 0 {
		max = strconv.FormatInt(cursor, 10)
	}
	endpoint := "https://xueqiu.com/statuses/livenews/list.json?since_id=-1&max_id=" + max +
		"&count=" + strconv.Itoa(limit)
	var w struct {
		Items []struct {
			ID        int64  `json:"id"`
			Text      string `json:"text"`
			CreatedAt int64  `json:"created_at"`
		} `json:"items"`
		NextMaxID int64 `json:"next_max_id"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return FeedPage{}, err
	}
	out := make([]Status, 0, len(w.Items))
	for _, it := range w.Items {
		if it.ID == 0 {
			continue
		}
		out = append(out, Status{
			ID: it.ID, Text: CleanPostText(it.Text), CreatedAt: it.CreatedAt,
			UserName: "7x24",
		})
	}
	return FeedPage{Statuses: out, NextMaxID: w.NextMaxID}, nil
}

// recommendPage reads one of the recommendation feeds. They answer
// `list` + `has_next_page` and page by number, so the cursor is the page.
func (c *Client) recommendPage(ctx context.Context, source FeedSource, limit int, cursor int64) (FeedPage, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	page := cursor
	if page < 1 {
		page = 1
	}
	var endpoint string
	switch source {
	case SourceNews:
		// 资讯 is the category feed the page calls with category=6.
		endpoint = "https://xueqiu.com/v4/statuses/public_timeline_by_category.json" +
			"?since_id=-1&max_id=-1&count=" + strconv.Itoa(limit) +
			"&category=6&page=" + strconv.FormatInt(page, 10)
	case SourceFund:
		endpoint = "https://xueqiu.com/statuses/fundx/public/list.json?count=" + strconv.Itoa(limit) +
			"&page=" + strconv.FormatInt(page, 10)
	case SourceInvestor:
		endpoint = "https://xueqiu.com/recommend-proxy/feed_investor.json?count=" + strconv.Itoa(limit) +
			"&page=" + strconv.FormatInt(page, 10)
	case SourceETF:
		endpoint = "https://xueqiu.com/recommend-proxy/feed_etf.json?count=" + strconv.Itoa(limit) +
			"&page=" + strconv.FormatInt(page, 10)
	default:
		return FeedPage{}, fmt.Errorf("xueqiu: %q is not a recommendation feed", source)
	}

	var w struct {
		List        []wireStatus `json:"list"`
		HasNextPage bool         `json:"has_next_page"`
		NextMaxID   int64        `json:"next_max_id"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return FeedPage{}, err
	}
	// 资讯 wraps each item as a JSON string in `data`, so a plain decode leaves
	// text empty. Read the raw list as well and fall back to that wrapper.
	var raw struct {
		List []struct {
			ID   int64  `json:"id"`
			Data string `json:"data"`
		} `json:"list"`
	}
	_ = c.Do(ctx, "GET", endpoint, nil, &raw)
	out := make([]Status, 0, len(w.List))
	for _, s := range w.List {
		if s.ID == 0 {
			continue
		}
		out = append(out, statusFrom(s))
	}
	if source == SourceNews {
		out = newsFromData(raw.List)
	}
	next := w.NextMaxID
	if next == 0 && w.HasNextPage && len(out) > 0 {
		// The page-number feeds have no max_id; carry the page forward.
		next = page + 1
	}
	return FeedPage{Statuses: out, NextMaxID: next}, nil
}

// newsFromData unwraps 资讯 items. Each entry's `data` is a JSON object with
// the real id/text/created_at; the outer row only carries the category.
func newsFromData(items []struct {
	ID   int64  `json:"id"`
	Data string `json:"data"`
}) []Status {
	out := make([]Status, 0, len(items))
	for _, it := range items {
		if it.Data == "" {
			continue
		}
		var inner wireStatus
		if err := json.Unmarshal([]byte(it.Data), &inner); err != nil {
			continue
		}
		if inner.ID == 0 {
			inner.ID = it.ID
		}
		if inner.ID == 0 {
			continue
		}
		out = append(out, statusFrom(inner))
	}
	return out
}
