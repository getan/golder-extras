package bapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type uploadedImage struct {
	URL    string  `json:"image_url"`
	Width  int     `json:"image_width"`
	Height int     `json:"image_height"`
	Size   float64 `json:"img_size"`
}

type dynamicPic struct {
	ImgSrc    string  `json:"img_src"`
	ImgWidth  int     `json:"img_width,omitempty"`
	ImgHeight int     `json:"img_height,omitempty"`
	ImgSize   float64 `json:"img_size,omitempty"`
}

type mediaCreateResponse struct {
	Data struct {
		Result       int    `json:"result"`
		ErrMsg       string `json:"errmsg"`
		DynamicID    int64  `json:"dynamic_id"`
		DynamicIDStr string `json:"dynamic_id_str"`
		DynID        int64  `json:"dyn_id"`
		DynIDStr     string `json:"dyn_id_str"`
		CreateResult int    `json:"create_result"`
	} `json:"data"`
}

func (r mediaCreateResponse) post(text string) (DynamicPost, error) {
	id, idStr := r.Data.DynamicID, strings.TrimSpace(r.Data.DynamicIDStr)
	if id == 0 && idStr == "" {
		id, idStr = r.Data.DynID, strings.TrimSpace(r.Data.DynIDStr)
	}
	if idStr == "" && id != 0 {
		idStr = strconv.FormatInt(id, 10)
	}
	if id == 0 && idStr != "" {
		id, _ = strconv.ParseInt(idStr, 10, 64)
	}
	if id == 0 && idStr == "" {
		msg := strings.TrimSpace(r.Data.ErrMsg)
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

// publishMediaDynamic uploads the images, then publishes an image dynamic via
// the modern create/dyn endpoint. Bilibili video is a separate submission
// (投稿) flow, not a dynamic attachment; uploadDynamicImage rejects it.
func (c *Client) publishMediaDynamic(ctx context.Context, text string, media []string, csrf string) (DynamicPost, error) {
	if len(media) > 9 {
		return DynamicPost{}, fmt.Errorf("bilibili: a dynamic supports at most 9 images")
	}
	pics := make([]dynamicPic, 0, len(media))
	for _, file := range media {
		img, err := c.uploadDynamicImage(ctx, file, csrf)
		if err != nil {
			return DynamicPost{}, err
		}
		pics = append(pics, dynamicPic{
			ImgSrc:    img.URL,
			ImgWidth:  img.Width,
			ImgHeight: img.Height,
			ImgSize:   img.Size,
		})
	}
	dynReq := map[string]any{
		"scene": 2,
		"pics":  pics,
		"meta": map[string]any{
			"app_meta": map[string]any{
				"from":     "create.dynamic.web",
				"mobi_app": "web",
			},
		},
	}
	if text != "" {
		dynReq["content"] = map[string]any{
			"contents": []any{map[string]any{
				"raw_text": text,
				"type":     1,
				"biz_id":   "",
			}},
		}
	}
	endpoint := c.apiBase + "/x/dynamic/feed/create/dyn?csrf=" + url.QueryEscape(csrf)
	var out mediaCreateResponse
	if err := c.postJSON(ctx, endpoint, map[string]any{"dyn_req": dynReq}, &out); err != nil {
		return DynamicPost{}, err
	}
	return out.post(text)
}

func (c *Client) uploadDynamicImage(ctx context.Context, path, csrf string) (uploadedImage, error) {
	path = strings.TrimSpace(path)
	info, err := os.Stat(path)
	if err != nil {
		return uploadedImage{}, fmt.Errorf("bilibili: media %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return uploadedImage{}, fmt.Errorf("bilibili: media %q is not a regular file", path)
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif":
	default:
		return uploadedImage{}, fmt.Errorf("bilibili: dynamic media supports jpg/png/gif (got %s); video is a separate 投稿 flow", ext)
	}
	file, err := os.Open(path)
	if err != nil {
		return uploadedImage{}, fmt.Errorf("bilibili: open %q: %w", path, err)
	}
	defer file.Close()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file_up", filepath.Base(path))
	if err != nil {
		return uploadedImage{}, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return uploadedImage{}, fmt.Errorf("bilibili: read %q: %w", path, err)
	}
	_ = writer.WriteField("category", "daily")
	_ = writer.WriteField("biz", "new_dyn")
	_ = writer.WriteField("csrf", csrf)
	if err := writer.Close(); err != nil {
		return uploadedImage{}, err
	}
	if err := c.throttle(ctx); err != nil {
		return uploadedImage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.apiBase+"/x/dynamic/feed/draw/upload_bfs", &body)
	if err != nil {
		return uploadedImage{}, err
	}
	c.setWriteHeaders(req)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return uploadedImage{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return uploadedImage{}, err
	}
	if err := writeStatus(resp); err != nil {
		return uploadedImage{}, err
	}
	var out struct {
		Data uploadedImage `json:"data"`
	}
	if err := unmarshalEnvelope(raw, &out); err != nil {
		return uploadedImage{}, err
	}
	if out.Data.URL == "" {
		return uploadedImage{}, fmt.Errorf("bilibili: image upload returned no image_url")
	}
	if out.Data.Size == 0 {
		out.Data.Size = float64(info.Size()) / 1024
	}
	return out.Data, nil
}

func (c *Client) postJSON(ctx context.Context, endpoint string, payload, out any) error {
	if err := c.throttle(ctx); err != nil {
		return err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	c.setWriteHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if err := writeStatus(resp); err != nil {
		return err
	}
	return unmarshalEnvelope(raw, out)
}

func (c *Client) setWriteHeaders(req *http.Request) {
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", c.webBase+"/")
	req.Header.Set("Origin", c.webBase)
	req.Header.Set("Accept", "application/json, text/plain, */*")
}

func writeStatus(resp *http.Response) error {
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized:
		return ErrLoginRequired
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable:
		return fmt.Errorf("bilibili: rate limited (HTTP %d)", resp.StatusCode)
	default:
		return fmt.Errorf("bilibili: HTTP %d", resp.StatusCode)
	}
}
