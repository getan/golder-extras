package feishucli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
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
// normalizes it to PNG. It first asks the page (which handles blob: URLs and
// CORS-enabled resources), then falls back to an HTTP GET carrying the
// browser's cookies for authenticated/static CDN images.
func (b *Browser) FetchImage(ctx context.Context, rawURL string) (ImageResult, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ImageResult{}, fmt.Errorf("image url is required")
	}
	if len(rawURL) > 8192 {
		return ImageResult{}, fmt.Errorf("image url is too long")
	}
	if strings.HasPrefix(rawURL, "data:image/") {
		return decodeImageDataURL(rawURL)
	}
	if !strings.HasPrefix(rawURL, "https://") &&
		!strings.HasPrefix(rawURL, "http://") &&
		!strings.HasPrefix(rawURL, "blob:") &&
		!strings.HasPrefix(rawURL, "data:image/") {
		return ImageResult{}, fmt.Errorf("unsupported image url")
	}
	pageRes, pageErr := b.fetchImageViaPage(ctx, rawURL)
	if pageErr == nil {
		return pageRes, nil
	}
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		httpRes, httpErr := b.fetchImageHTTP(ctx, rawURL)
		if httpErr == nil {
			return httpRes, nil
		}
		return ImageResult{}, fmt.Errorf("fetch image failed: %v; fallback: %w", pageErr, httpErr)
	}
	return ImageResult{}, pageErr
}

func (b *Browser) fetchImageViaPage(ctx context.Context, rawURL string) (ImageResult, error) {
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

func decodeImageDataURL(raw string) (ImageResult, error) {
	comma := strings.IndexByte(raw, ',')
	if comma < 0 {
		return ImageResult{}, fmt.Errorf("invalid image data URL")
	}
	header, payload := raw[:comma], raw[comma+1:]
	if !strings.Contains(strings.ToLower(header), ";base64") {
		return ImageResult{}, fmt.Errorf("image data URL is not base64")
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return ImageResult{}, fmt.Errorf("decode image data URL: %w", err)
	}
	pngData, width, height, err := normalizeImagePNG(data, 1600)
	if err != nil {
		return ImageResult{}, err
	}
	return ImageResult{
		MimeType: "image/png",
		Data:     base64.StdEncoding.EncodeToString(pngData),
		Width:    width,
		Height:   height,
	}, nil
}

func normalizeImagePNG(data []byte, maxDim int) ([]byte, int, int, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode image: %w", err)
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, 0, 0, fmt.Errorf("image has no pixels")
	}
	nw, nh := w, h
	if maxDim > 0 && (w > maxDim || h > maxDim) {
		scale := math.Min(float64(maxDim)/float64(w), float64(maxDim)/float64(h))
		nw = max(1, int(math.Round(float64(w)*scale)))
		nh = max(1, int(math.Round(float64(h)*scale)))
	}
	var out image.Image = img
	if nw != w || nh != h {
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		for y := 0; y < nh; y++ {
			sy := bounds.Min.Y + y*h/nh
			for x := 0; x < nw; x++ {
				sx := bounds.Min.X + x*w/nw
				dst.Set(x, y, img.At(sx, sy))
			}
		}
		out = dst
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, 0, 0, fmt.Errorf("encode PNG: %w", err)
	}
	return buf.Bytes(), nw, nh, nil
}

type cdpCookie struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Domain string `json:"domain,omitempty"`
	Path   string `json:"path,omitempty"`
}

func (b *Browser) fetchImageHTTP(ctx context.Context, rawURL string) (ImageResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return ImageResult{}, err
	}
	ua := b.userAgentOverride
	if ua == "" {
		ua = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/png,image/jpeg,image/*,*/*;q=0.8")
	if ref := b.currentHref(ctx); ref != "" {
		req.Header.Set("Referer", ref)
	}
	if b.ws != nil && b.sessionID != "" {
		var out struct {
			Cookies []cdpCookie `json:"cookies"`
		}
		if err := b.ws.call(ctx, b.sessionID, "Network.getCookies", map[string]any{"urls": []string{rawURL}}, &out); err == nil {
			parts := make([]string, 0, len(out.Cookies))
			for _, c := range out.Cookies {
				if c.Name != "" {
					parts = append(parts, c.Name+"="+c.Value)
				}
			}
			if len(parts) > 0 {
				req.Header.Set("Cookie", strings.Join(parts, "; "))
			}
		}
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return ImageResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ImageResult{}, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil {
		return ImageResult{}, err
	}
	if len(body) == 0 {
		return ImageResult{}, fmt.Errorf("empty image response")
	}
	pngData, width, height, err := normalizeImagePNG(body, 1600)
	if err != nil {
		return ImageResult{}, err
	}
	return ImageResult{
		MimeType: "image/png",
		Data:     base64.StdEncoding.EncodeToString(pngData),
		Width:    width,
		Height:   height,
	}, nil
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
	b, err := s.ensureBrowserPage(ctx)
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
