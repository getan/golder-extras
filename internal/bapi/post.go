package bapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// DynamicPost is one published Bilibili dynamic.
type DynamicPost struct {
	ID    int64  `json:"id"`
	IDStr string `json:"id_str"`
	URL   string `json:"url"`
	Text  string `json:"text"`
}

// PublishDynamic posts a plain-text dynamic (动态). It needs a signed-in
// session and the bili_jct CSRF cookie; Bilibili's write endpoints reject a
// visitor.
func (c *Client) PublishDynamic(ctx context.Context, text string, media []string) (DynamicPost, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(media) == 0 {
		return DynamicPost{}, fmt.Errorf("bilibili: post text or media is required")
	}
	if !c.HasSession() {
		return DynamicPost{}, ErrLoginRequired
	}
	csrf := c.CSRFToken()
	if csrf == "" {
		return DynamicPost{}, fmt.Errorf("bilibili: bili_jct cookie is missing; run `golder-bilibili login` again")
	}
	if len(media) > 0 {
		return c.publishMediaDynamic(ctx, text, media, csrf)
	}
	form := url.Values{
		"dynamic_id":        {"0"},
		"type":              {"4"},
		"rid":               {"0"},
		"content":           {text},
		"up_choose_comment": {"0"},
		"up_close_comment":  {"0"},
		"extension":         {`{"emoji_type":1,"from":{"emoji_type":1},"flag_cfg":{}}`},
		"at_uids":           {""},
		"ctrl":              {"[]"},
		"csrf_token":        {csrf},
		"csrf":              {csrf},
	}
	base := c.vcBase
	if base == "" {
		base = vcBaseURL
	}
	var out struct {
		Data struct {
			Result       int    `json:"result"`
			ErrMsg       string `json:"errmsg"`
			DynamicID    int64  `json:"dynamic_id"`
			DynamicIDStr string `json:"dynamic_id_str"`
			CreateResult int    `json:"create_result"`
		} `json:"data"`
	}
	if err := c.Do(ctx, http.MethodPost, base+"/dynamic_svr/v1/dynamic_svr/create", form, &out); err != nil {
		return DynamicPost{}, err
	}
	id, idStr := out.Data.DynamicID, strings.TrimSpace(out.Data.DynamicIDStr)
	if idStr == "" && id != 0 {
		idStr = strconv.FormatInt(id, 10)
	}
	if id == 0 && idStr != "" {
		id, _ = strconv.ParseInt(idStr, 10, 64)
	}
	if id == 0 && idStr == "" {
		msg := strings.TrimSpace(out.Data.ErrMsg)
		if msg == "" {
			msg = "response carried no dynamic id"
		}
		return DynamicPost{}, fmt.Errorf("bilibili: dynamic was not created: %s", msg)
	}
	return DynamicPost{
		ID:    id,
		IDStr: idStr,
		URL:   "https://t.bilibili.com/" + idStr,
		Text:  text,
	}, nil
}
