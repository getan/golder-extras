package xqapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// WatchGroup is one 自选分组.
type WatchGroup struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// WatchItem is one symbol in a watch group.
type WatchItem struct {
	Symbol string `json:"symbol"`
	Name   string `json:"name"`
	Remark string `json:"remark,omitempty"`
}

// WatchGroups lists the account's 自选 groups. A signed-in cookie is required;
// the anonymous token answers 用户id无效 (60201).
func (c *Client) WatchGroups(ctx context.Context) ([]WatchGroup, error) {
	endpoint := "https://stock.xueqiu.com/v5/stock/portfolio/list.json?system=true"
	var w struct {
		Data struct {
			Stocks []struct {
				ID    int64  `json:"id"`
				Name  string `json:"name"`
				Count int    `json:"symbol_count"`
			} `json:"stocks"`
		} `json:"data"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return nil, err
	}
	out := make([]WatchGroup, 0, len(w.Data.Stocks))
	for _, g := range w.Data.Stocks {
		if g.ID > 0 {
			continue // negative ids are the system virtual groups
		}
		out = append(out, WatchGroup{ID: g.ID, Name: g.Name, Count: g.Count})
	}
	return out, nil
}

// WatchItems returns one group's symbols, optionally with live quotes.
func (c *Client) WatchItems(ctx context.Context, pid int64) ([]WatchItem, error) {
	endpoint := fmt.Sprintf(
		"https://stock.xueqiu.com/v5/stock/portfolio/stock/list.json?size=1000&category=1&pid=%d", pid)
	var w struct {
		Data struct {
			Stocks []struct {
				Symbol string `json:"symbol"`
				Name   string `json:"name"`
				Remark string `json:"remark"`
			} `json:"stocks"`
		} `json:"data"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return nil, err
	}
	out := make([]WatchItem, 0, len(w.Data.Stocks))
	for _, s := range w.Data.Stocks {
		out = append(out, WatchItem{Symbol: s.Symbol, Name: s.Name, Remark: s.Remark})
	}
	return out, nil
}

// Cube is one 组合 (a simulated portfolio, ZHxxxx).
type Cube struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	NetValue    float64 `json:"net_value"`
	DailyGain   float64 `json:"daily_gain"`
	MonthlyGain float64 `json:"monthly_gain"`
	TotalGain   float64 `json:"total_gain"`
	Annualized  float64 `json:"annualized_gain"`
}

// CubeQuote returns one 组合's live net value.
func (c *Client) CubeQuote(ctx context.Context, symbol string) (Cube, error) {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if symbol == "" {
		return Cube{}, fmt.Errorf("xueqiu: cube symbol is required")
	}
	endpoint := "https://xueqiu.com/cubes/quote.json?code=" + url.QueryEscape(symbol)
	var w map[string]struct {
		Symbol      string    `json:"symbol"`
		Name        string    `json:"name"`
		NetValue    FlexFloat `json:"net_value"`
		DailyGain   FlexFloat `json:"daily_gain"`
		MonthlyGain FlexFloat `json:"monthly_gain"`
		TotalGain   FlexFloat `json:"total_gain"`
		Annualized  FlexFloat `json:"annualized_gain"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return Cube{}, err
	}
	v, ok := w[symbol]
	if !ok {
		for _, vv := range w {
			v = vv
			break
		}
	}
	return Cube{
		Symbol: v.Symbol, Name: v.Name,
		NetValue: v.NetValue.Float(), DailyGain: v.DailyGain.Float(),
		MonthlyGain: v.MonthlyGain.Float(), TotalGain: v.TotalGain.Float(),
		Annualized: v.Annualized.Float(),
	}, nil
}

// Holding is one position inside a 组合's latest rebalance.
type Holding struct {
	Symbol string  `json:"stock_symbol"`
	Name   string  `json:"stock_name"`
	Weight float64 `json:"weight"`
}

// HotCube is one row of 组合广场. The ranking endpoint returns a partial
// object: it carries performance figures but not holdings, which is why
// opening one still reads CubeQuote + Holdings.
type HotCube struct {
	Symbol      string  `json:"symbol"`
	Name        string  `json:"name"`
	NetValue    float64 `json:"net_value"`
	DailyGain   float64 `json:"daily_gain"`
	MonthlyGain float64 `json:"monthly_gain"`
	TotalGain   float64 `json:"total_gain"`
	Annualized  float64 `json:"annualized_gain"`
	Followers   int     `json:"followers_count"`
}

// HotCubes lists 组合广场's ranking, newest by the chosen window. profit is
// "daily_gain", "monthly_gain" or "annualized_gain_rate"; anything else falls
// back to the monthly list. This is what lets a person find a 组合 without
// already knowing its ZH code.
func (c *Client) HotCubes(ctx context.Context, profit string, limit int) ([]HotCube, error) {
	switch profit {
	case "daily_gain", "monthly_gain", "annualized_gain_rate":
	default:
		profit = "monthly_gain"
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	endpoint := fmt.Sprintf(
		"https://xueqiu.com/cubes/discover/rank/cube/list.json?category=12&count=%d&market=cn&profit=%s",
		limit, url.QueryEscape(profit))
	var w struct {
		List []struct {
			Symbol      string    `json:"symbol"`
			Name        string    `json:"name"`
			NetValue    FlexFloat `json:"net_value"`
			DailyGain   FlexFloat `json:"daily_gain"`
			MonthlyGain FlexFloat `json:"monthly_gain"`
			TotalGain   FlexFloat `json:"total_gain"`
			Annualized  FlexFloat `json:"annualized_gain_rate"`
			Followers   int       `json:"followers_count"`
		} `json:"list"`
		ResultData struct {
			List json.RawMessage `json:"list"`
		} `json:"result_data"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return nil, err
	}
	out := make([]HotCube, 0, len(w.List))
	for _, v := range w.List {
		out = append(out, HotCube{
			Symbol: v.Symbol, Name: v.Name,
			NetValue: v.NetValue.Float(), DailyGain: v.DailyGain.Float(),
			MonthlyGain: v.MonthlyGain.Float(), TotalGain: v.TotalGain.Float(),
			Annualized: v.Annualized.Float(), Followers: v.Followers,
		})
	}
	return out, nil
}

// Holdings returns the current positions of one 组合.
func (c *Client) Holdings(ctx context.Context, symbol string) ([]Holding, error) {
	symbol = strings.ToUpper(strings.TrimSpace(symbol))
	if symbol == "" {
		return nil, fmt.Errorf("xueqiu: cube symbol is required")
	}
	endpoint := "https://xueqiu.com/cubes/rebalancing/current.json?cube_symbol=" + url.QueryEscape(symbol)
	var w struct {
		LastRB struct {
			Holdings []struct {
				Symbol string    `json:"stock_symbol"`
				Name   string    `json:"stock_name"`
				Weight FlexFloat `json:"weight"`
			} `json:"holdings"`
		} `json:"last_rb"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return nil, err
	}
	out := make([]Holding, 0, len(w.LastRB.Holdings))
	for _, h := range w.LastRB.Holdings {
		out = append(out, Holding{Symbol: h.Symbol, Name: h.Name, Weight: h.Weight.Float()})
	}
	return out, nil
}

// rawJSON is used where the caller wants the provider's own shape.
func rawJSON(b []byte, out *json.RawMessage) {
	if out != nil {
		*out = append((*out)[:0], b...)
	}
}
