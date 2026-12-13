package xqapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Quote is one instrument's snapshot, trimmed to what a TUI shows.
type Quote struct {
	Symbol    string  `json:"symbol"`
	Name      string  `json:"name"`
	Current   float64 `json:"current"`
	Percent   float64 `json:"percent"`
	Change    float64 `json:"chg"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	LastClose float64 `json:"last_close"`
	Volume    int64   `json:"volume"`
	Amount    float64 `json:"amount"`
	MarketCap float64 `json:"market_capital"`
	PeTTM     float64 `json:"pe_ttm"`
	Pb        float64 `json:"pb"`
	Turnover  float64 `json:"turnover_rate"`
	Status    string  `json:"status"`
}

// wireQuote is the provider's quote object. Only the fields used are declared.
type wireQuote struct {
	Symbol    string    `json:"symbol"`
	Name      string    `json:"name"`
	Current   FlexFloat `json:"current"`
	Percent   FlexFloat `json:"percent"`
	Chg       FlexFloat `json:"chg"`
	Open      FlexFloat `json:"open"`
	High      FlexFloat `json:"high"`
	Low       FlexFloat `json:"low"`
	LastClose FlexFloat `json:"last_close"`
	Volume    FlexFloat `json:"volume"`
	Amount    FlexFloat `json:"amount"`
	MarketCap FlexFloat `json:"market_capital"`
	PeTTM     FlexFloat `json:"pe_ttm"`
	Pb        FlexFloat `json:"pb"`
	Turnover  FlexFloat `json:"turnover_rate"`
}

// Quote returns one instrument's snapshot.
func (c *Client) Quote(ctx context.Context, symbol string) (Quote, error) {
	symbol = NormalizeSymbol(symbol)
	if symbol == "" {
		return Quote{}, fmt.Errorf("xueqiu: symbol is required")
	}
	endpoint := "https://stock.xueqiu.com/v5/stock/quote.json?extend=detail&symbol=" + url.QueryEscape(symbol)
	var w struct {
		Data struct {
			Market struct {
				Status string `json:"status"`
			} `json:"market"`
			Quote wireQuote `json:"quote"`
		} `json:"data"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return Quote{}, err
	}
	q := quoteFrom(w.Data.Quote)
	q.Status = w.Data.Market.Status
	return q, nil
}

// BatchQuote returns several snapshots in one request, which is how the
// watchlist refreshes without one call per row.
func (c *Client) BatchQuote(ctx context.Context, symbols []string) ([]Quote, error) {
	clean := make([]string, 0, len(symbols))
	for _, s := range symbols {
		if s = NormalizeSymbol(s); s != "" {
			clean = append(clean, s)
		}
	}
	if len(clean) == 0 {
		return nil, fmt.Errorf("xueqiu: no valid symbols")
	}
	if len(clean) > 100 {
		clean = clean[:100]
	}
	endpoint := "https://stock.xueqiu.com/v5/stock/batch/quote.json?symbol=" +
		url.QueryEscape(strings.Join(clean, ","))
	var w struct {
		Data struct {
			Items []struct {
				Market struct {
					Status string `json:"status"`
				} `json:"market"`
				Quote wireQuote `json:"quote"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return nil, err
	}
	out := make([]Quote, 0, len(w.Data.Items))
	for _, it := range w.Data.Items {
		q := quoteFrom(it.Quote)
		q.Status = it.Market.Status
		out = append(out, q)
	}
	return out, nil
}

func quoteFrom(w wireQuote) Quote {
	return Quote{
		Symbol: w.Symbol, Name: w.Name,
		Current: w.Current.Float(), Percent: w.Percent.Float(), Change: w.Chg.Float(),
		Open: w.Open.Float(), High: w.High.Float(), Low: w.Low.Float(),
		LastClose: w.LastClose.Float(), Volume: int64(w.Volume.Float()),
		Amount: w.Amount.Float(), MarketCap: w.MarketCap.Float(),
		PeTTM: w.PeTTM.Float(), Pb: w.Pb.Float(), Turnover: w.Turnover.Float(),
	}
}

// Candle is one K-line bar.
type Candle struct {
	Time    int64   `json:"time"`
	Open    float64 `json:"open"`
	High    float64 `json:"high"`
	Low     float64 `json:"low"`
	Close   float64 `json:"close"`
	Volume  int64   `json:"volume"`
	Percent float64 `json:"percent"`
}

// Kline returns up to count bars ending now. period is day/week/month/60m/30m/1m.
func (c *Client) Kline(ctx context.Context, symbol, period string, count int) ([]Candle, error) {
	symbol = NormalizeSymbol(symbol)
	if symbol == "" {
		return nil, fmt.Errorf("xueqiu: symbol is required")
	}
	switch period {
	case "day", "week", "month", "60m", "30m", "1m":
	default:
		period = "day"
	}
	if count <= 0 || count > 500 {
		count = 60
	}
	begin := time.Now().Add(24 * time.Hour).UnixMilli()
	endpoint := fmt.Sprintf(
		"https://stock.xueqiu.com/v5/stock/chart/kline.json?symbol=%s&begin=%d&period=%s&type=before&count=-%d&indicator=kline,pe,pb,ps,pcf,market_capital,agt,ggt,balance",
		url.QueryEscape(symbol), begin, period, count)
	var w struct {
		Data struct {
			// item is one row per bar, each row a column array; column names
			// the positions.
			Item   [][]float64 `json:"item"`
			Column []string    `json:"column"`
		} `json:"data"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return nil, err
	}
	idx := map[string]int{}
	for i, name := range w.Data.Column {
		idx[name] = i
	}
	pick := func(row []float64, name string) float64 {
		if i, ok := idx[name]; ok && i < len(row) {
			return row[i]
		}
		return 0
	}
	out := make([]Candle, 0, len(w.Data.Item))
	for _, row := range w.Data.Item {
		out = append(out, Candle{
			Time: int64(pick(row, "timestamp")),
			Open: pick(row, "open"), High: pick(row, "high"),
			Low: pick(row, "low"), Close: pick(row, "close"),
			Volume: int64(pick(row, "volume")), Percent: pick(row, "percent"),
		})
	}
	return out, nil
}

// SymbolHit is one search suggestion.
type SymbolHit struct {
	Symbol string `json:"symbol"`
	Name   string `json:"name"`
	Type   int    `json:"type"`
}

// Search resolves a name or code to instruments.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]SymbolHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("xueqiu: query is required")
	}
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	endpoint := "https://xueqiu.com/query/v1/suggest_stock.json?q=" + url.QueryEscape(query) +
		"&count=" + strconv.Itoa(limit)
	var w struct {
		Data []struct {
			Code      string `json:"code"`
			Query     string `json:"query"`
			StockType int    `json:"stock_type"`
		} `json:"data"`
	}
	if err := c.Do(ctx, "GET", endpoint, nil, &w); err != nil {
		return nil, err
	}
	out := make([]SymbolHit, 0, len(w.Data))
	for _, d := range w.Data {
		out = append(out, SymbolHit{Symbol: d.Code, Name: d.Query, Type: d.StockType})
	}
	return out, nil
}

// NormalizeSymbol upper-cases a code and adds the exchange prefix when the
// person typed a bare A-share number: 600000 -> SH600000, 000001 -> SZ000001.
// A 5-digit code is Hong Kong and stays bare: Xueqiu answers HK00700 with an
// empty quote object and 00700 with the real one. Anything with letters is
// kept as typed.
func NormalizeSymbol(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	if strings.ContainsAny(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		// A caller may still send HK00700; the provider wants 00700.
		if strings.HasPrefix(s, "HK") && len(s) == 7 {
			return s[2:]
		}
		return s
	}
	switch len(s) {
	case 6:
		switch {
		case strings.HasPrefix(s, "6"):
			return "SH" + s
		case strings.HasPrefix(s, "0"), strings.HasPrefix(s, "3"):
			return "SZ" + s
		case strings.HasPrefix(s, "8"), strings.HasPrefix(s, "4"):
			return "BJ" + s
		}
	case 5:
		return s
	}
	return s
}

// quoteJSON is a small helper for tests and diagnostics.
func quoteJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
