package feishucli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

func fetchImageJS(rawURL string) string {
	u, _ := json.Marshal(rawURL)
	return `(async () => {
  const url = ` + string(u) + `;
  try {
    const resp = await fetch(url, {credentials: 'include'});
    if (!resp.ok) return JSON.stringify({error: 'HTTP ' + resp.status});
    const blob = await resp.blob();
    if (blob.size > 16 * 1024 * 1024) return JSON.stringify({error: 'image is too large'});
    let bmp;
    try { bmp = await createImageBitmap(blob); } catch (e) { return JSON.stringify({error: 'decode image: ' + e}); }
    const maxW = 1600, maxH = 1600;
    const scale = Math.min(1, maxW / bmp.width, maxH / bmp.height);
    const w = Math.max(1, Math.round(bmp.width * scale));
    const h = Math.max(1, Math.round(bmp.height * scale));
    const canvas = document.createElement('canvas');
    canvas.width = w; canvas.height = h;
    const ctx = canvas.getContext('2d');
    if (!ctx) return JSON.stringify({error: 'canvas unavailable'});
    ctx.drawImage(bmp, 0, 0, w, h);
    if (bmp.close) bmp.close();
    const dataUrl = canvas.toDataURL('image/png');
    const comma = dataUrl.indexOf(',');
    if (comma < 0) return JSON.stringify({error: 'encode png failed'});
    return JSON.stringify({data: dataUrl.slice(comma + 1), width: w, height: h});
  } catch (e) {
    return JSON.stringify({error: String(e)});
  }
})()`
}

// FetchImage reads one page-visible image with the browser's own session and
// normalizes it to PNG, so blob: URLs and authenticated CDN URLs both work.
func (b *Browser) FetchImage(ctx context.Context, rawURL string) (ImageResult, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ImageResult{}, fmt.Errorf("image url is required")
	}
	if len(rawURL) > 8192 {
		return ImageResult{}, fmt.Errorf("image url is too long")
	}
	if !strings.HasPrefix(rawURL, "https://") &&
		!strings.HasPrefix(rawURL, "http://") &&
		!strings.HasPrefix(rawURL, "blob:") &&
		!strings.HasPrefix(rawURL, "data:image/") {
		return ImageResult{}, fmt.Errorf("unsupported image url")
	}
	raw, err := b.eval(ctx, fetchImageJS(rawURL))
	if err != nil {
		return ImageResult{}, err
	}
	var encoded string
	if err := json.Unmarshal(raw, &encoded); err != nil {
		return ImageResult{}, fmt.Errorf("decode image value: %w", err)
	}
	var out struct {
		Data   string `json:"data"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal([]byte(encoded), &out); err != nil {
		return ImageResult{}, fmt.Errorf("decode image result: %w", err)
	}
	if out.Error != "" {
		return ImageResult{}, fmt.Errorf("fetch image: %s", out.Error)
	}
	if out.Data == "" {
		return ImageResult{}, fmt.Errorf("fetch image: empty data")
	}
	if len(out.Data) > 16<<20 {
		return ImageResult{}, fmt.Errorf("image data is too large")
	}
	return ImageResult{MimeType: "image/png", Data: out.Data, Width: out.Width, Height: out.Height}, nil
}

// Image fetches one image on demand and caches the normalized PNG in memory.
func (s *Service) Image(ctx context.Context, rawURL string) (ImageResult, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ImageResult{}, fmt.Errorf("image url is required")
	}
	if s.images != nil {
		if res, ok := s.images[rawURL]; ok {
			return res, nil
		}
	}
	b, err := s.ensureBrowser(ctx)
	if err != nil {
		return ImageResult{}, err
	}
	if err := s.requireMessengerAndLogin(ctx, b); err != nil {
		return ImageResult{}, err
	}
	res, err := b.FetchImage(ctx, rawURL)
	if err != nil {
		if isConnectionError(err) {
			s.dropBrowser()
		}
		return ImageResult{}, err
	}
	if s.images == nil || len(s.images) >= 16 {
		s.images = make(map[string]ImageResult)
	}
	s.images[rawURL] = res
	return res, nil
}
