package xhscli

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	creatorEdithHost  = "https://edith.xiaohongshu.com"
	creatorHost       = "https://creator.xiaohongshu.com"
	creatorUploadHost = "https://ros-upload.xiaohongshu.com"

	creatorUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/145.0.0.0 Safari/537.36"

	// The creator-platform signature uses the fixed key/iv published in the
	// web bundle; unlike the main-site x-s, it is a stable pure algorithm.
	creatorAESKey = "7cc4adla5ay0701v"
	creatorAESIV  = "4uzjr7mbsibcaldp"
	creatorX2     = "0|0|0|1|0|0|1|0|0|0|1|0|0|0|0|1|0|0|0"

	creatorImageBusinessBinds = `{"version":1,"noteId":0,"bizType":0,"noteOrderBind":{},"notePostTiming":{},"noteCollectionBind":{"id":""},"noteSketchCollectionBind":{"id":""},"noteCopyBind":{"copyable":false},"interactionPermissionBind":{"commentPermission":0},"optionRelationList":[]}`
	creatorVideoBusinessBinds = `{"version":1,"noteId":0,"bizType":0,"noteOrderBind":{},"notePostTiming":{},"noteCollectionBind":{"id":""},"noteSketchCollectionBind":{"id":""},"noteCopyBind":{"copyable":true},"interactionPermissionBind":{"commentPermission":0},"optionRelationList":[]}`
	creatorNoteSource         = `{"type":"web","ids":"","extraInfo":"{\"subType\":\"official\",\"systemId\":\"web\"}"}`
	creatorContextJSON        = `{"recommend_title":{"recommend_title_id":"","is_use":3,"used_index":-1},"recommendTitle":[],"recommend_topics":{"used":[]}}`
	creatorCoverExtra         = `{"cover_recommend":{"isUseRecommend":false,"isAiCover":false}}`
)

var creatorHTTP = &http.Client{Timeout: 5 * time.Minute}

// signCreator implements the creator-platform X-S signature:
// MD5("url="+api+body) -> base64 -> AES-128-CBC/hex -> base64(XYW_ envelope).
func signCreator(api string, body []byte, a1 string, now time.Time) (xs, xt string, err error) {
	content := "url=" + api
	if body != nil {
		content += string(body)
	}
	sum := md5.Sum([]byte(content))
	x1 := hex.EncodeToString(sum[:])
	x4 := now.UnixMilli()
	plaintext := fmt.Sprintf("x1=%s;x2=%s;x3=%s;x4=%d;", x1, creatorX2, a1, x4)
	b64 := base64.StdEncoding.EncodeToString([]byte(plaintext))

	block, err := aes.NewCipher([]byte(creatorAESKey))
	if err != nil {
		return "", "", err
	}
	padded := pkcs7Pad([]byte(b64), aes.BlockSize)
	encrypted := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, []byte(creatorAESIV)).CryptBlocks(encrypted, padded)

	envelope := struct {
		SignSvn     string `json:"signSvn"`
		SignType    string `json:"signType"`
		AppID       string `json:"appId"`
		SignVersion string `json:"signVersion"`
		Payload     string `json:"payload"`
	}{
		SignSvn:     "56",
		SignType:    "x2",
		AppID:       "ugc",
		SignVersion: "1",
		Payload:     hex.EncodeToString(encrypted),
	}
	envBytes, err := json.Marshal(envelope)
	if err != nil {
		return "", "", err
	}
	return "XYW_" + base64.StdEncoding.EncodeToString(envBytes), strconv.FormatInt(x4, 10), nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	padding := blockSize - len(data)%blockSize
	out := make([]byte, len(data)+padding)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(padding)
	}
	return out
}

func marshalCompact(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

type creatorAPI struct {
	jar  map[string]string
	a1   string
	http *http.Client
}

func (b *Browser) newCreatorAPI(ctx context.Context) (*creatorAPI, error) {
	jar, err := b.creatorCookies(ctx)
	if err != nil {
		return nil, err
	}
	if jar["web_session"] == "" {
		return nil, ErrLoginRequired
	}
	if jar["a1"] == "" {
		return nil, fmt.Errorf("xiaohongshu a1 cookie is missing; run `golder-xhs login` again")
	}
	return &creatorAPI{jar: jar, a1: jar["a1"], http: creatorHTTP}, nil
}

func (b *Browser) creatorCookies(ctx context.Context) (map[string]string, error) {
	if err := b.ensurePage(ctx); err != nil {
		return nil, err
	}
	var out struct {
		Cookies []struct {
			Name   string `json:"name"`
			Value  string `json:"value"`
			Domain string `json:"domain"`
		} `json:"cookies"`
	}
	if err := b.ws.call(ctx, b.sessionID, "Network.getAllCookies", nil, &out); err != nil {
		return nil, fmt.Errorf("read browser cookies: %w", err)
	}
	jar := make(map[string]string, len(out.Cookies))
	for _, ck := range out.Cookies {
		if ck.Name == "" || ck.Value == "" || !strings.Contains(ck.Domain, "xiaohongshu.com") {
			continue
		}
		jar[ck.Name] = ck.Value
	}
	return jar, nil
}

func (c *creatorAPI) cookieHeader() string {
	names := make([]string, 0, len(c.jar))
	for name := range c.jar {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+"="+c.jar[name])
	}
	return strings.Join(parts, "; ")
}

func (c *creatorAPI) setCreatorHeaders(req *http.Request, xs, xt string) {
	req.Header.Set("User-Agent", creatorUserAgent)
	req.Header.Set("Cookie", c.cookieHeader())
	req.Header.Set("Origin", creatorHost)
	req.Header.Set("Referer", creatorHost+"/")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	req.Header.Set("x-s", xs)
	req.Header.Set("x-t", xt)
}

type creatorResponse struct {
	Success bool            `json:"success"`
	Code    int             `json:"code"`
	Msg     string          `json:"msg"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func parseCreatorResponse(raw []byte, out any) error {
	var resp creatorResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return fmt.Errorf("decode xiaohongshu response: %w", err)
	}
	if !resp.Success {
		msg := strings.TrimSpace(resp.Msg)
		if msg == "" {
			msg = strings.TrimSpace(resp.Message)
		}
		if msg == "" {
			msg = fmt.Sprintf("code %d", resp.Code)
		}
		if resp.Code == -100 {
			return ErrLoginRequired
		}
		return fmt.Errorf("xiaohongshu creator API: %s", msg)
	}
	if out != nil && len(resp.Data) > 0 {
		if err := json.Unmarshal(resp.Data, out); err != nil {
			return fmt.Errorf("decode xiaohongshu data: %w", err)
		}
	}
	return nil
}

func creatorStatusError(status int, body []byte) error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrLoginRequired
	case 406, 461, 471:
		return fmt.Errorf("xiaohongshu risk control (HTTP %d); wait and retry, or finish verification in the browser", status)
	case http.StatusTooManyRequests:
		return fmt.Errorf("xiaohongshu rate limited (HTTP %d)", status)
	}
	text := strings.TrimSpace(string(body))
	if len(text) > 200 {
		text = text[:200]
	}
	return fmt.Errorf("xiaohongshu creator HTTP %d: %s", status, text)
}

func (c *creatorAPI) do(ctx context.Context, method, host, api string, body []byte, out any) (http.Header, error) {
	xs, xt, err := signCreator(api, body, c.a1, time.Now())
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, host+api, reader)
	if err != nil {
		return nil, err
	}
	c.setCreatorHeaders(req, xs, xt)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.Header, creatorStatusError(resp.StatusCode, raw)
	}
	return resp.Header, parseCreatorResponse(raw, out)
}

type uploadPermit struct {
	FileID string
	Token  string
}

func (c *creatorAPI) permit(ctx context.Context, scene string, count int) ([]uploadPermit, error) {
	api := fmt.Sprintf("/api/media/v1/upload/web/permit?biz_name=spectrum&scene=%s&file_count=%d&version=1&source=web", scene, count)
	var data struct {
		UploadTempPermits []struct {
			FileIDs []string `json:"fileIds"`
			Token   string   `json:"token"`
		} `json:"uploadTempPermits"`
	}
	if _, err := c.do(ctx, http.MethodGet, creatorEdithHost, api, nil, &data); err != nil {
		return nil, err
	}
	if len(data.UploadTempPermits) == 0 {
		return nil, fmt.Errorf("xiaohongshu upload permit returned no permits")
	}
	p := data.UploadTempPermits[0]
	if len(p.FileIDs) < count || p.Token == "" {
		return nil, fmt.Errorf("xiaohongshu upload permit incomplete")
	}
	out := make([]uploadPermit, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, uploadPermit{FileID: spectrumID(p.FileIDs[i]), Token: p.Token})
	}
	return out, nil
}

func spectrumID(fileID string) string {
	trimmed := strings.TrimPrefix(strings.TrimSpace(fileID), "/")
	parts := strings.Split(trimmed, "/")
	return "spectrum/" + parts[len(parts)-1]
}

func (c *creatorAPI) upload(ctx context.Context, permit uploadPermit, path, contentType string) (http.Header, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	url := creatorUploadHost + "/" + permit.FileID
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, file)
	if err != nil {
		return nil, err
	}
	req.ContentLength = info.Size()
	req.Header.Set("User-Agent", creatorUserAgent)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-Cos-Security-Token", permit.Token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upload %s: %w", filepath.Base(path), err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.Header, fmt.Errorf("upload %s: HTTP %d", filepath.Base(path), resp.StatusCode)
	}
	return resp.Header, nil
}

type uploadedImage struct {
	FileID   string
	Width    int
	Height   int
	Size     int64
	MimeType string
}

type notePrivacyInfo struct {
	OpType  int   `json:"op_type"`
	Type    int   `json:"type"`
	UserIDs []any `json:"user_ids"`
}

type noteCapaTrace struct {
	ContextJSON string `json:"contextJson"`
}

type noteCommon struct {
	Type          string          `json:"type"`
	Title         string          `json:"title"`
	NoteID        string          `json:"note_id"`
	Desc          string          `json:"desc"`
	Source        string          `json:"source"`
	BusinessBinds string          `json:"business_binds"`
	Ats           []any           `json:"ats"`
	HashTag       []any           `json:"hash_tag"`
	PrivacyInfo   notePrivacyInfo `json:"privacy_info"`
	GoodsInfo     map[string]any  `json:"goods_info"`
	BizRelations  []any           `json:"biz_relations"`
	CapaTraceInfo noteCapaTrace   `json:"capa_trace_info"`
}

type imageNoteEntry struct {
	FileID   string `json:"file_id"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Metadata struct {
		Source int `json:"source"`
	} `json:"metadata"`
	ExtraInfoJSON string `json:"extra_info_json"`
}

type imageNoteInfo struct {
	Images []imageNoteEntry `json:"images"`
}

type imageNotePayload struct {
	Common    noteCommon     `json:"common"`
	ImageInfo *imageNoteInfo `json:"image_info"`
	VideoInfo any            `json:"video_info"`
}

func buildImageNotePayload(title, desc string, images []uploadedImage) ([]byte, error) {
	common := noteCommon{
		Type:          "normal",
		Title:         title,
		Desc:          desc,
		Source:        creatorNoteSource,
		BusinessBinds: creatorImageBusinessBinds,
		Ats:           []any{},
		HashTag:       []any{},
		PrivacyInfo:   notePrivacyInfo{OpType: 1, Type: 0, UserIDs: []any{}},
		GoodsInfo:     map[string]any{},
		BizRelations:  []any{},
		CapaTraceInfo: noteCapaTrace{ContextJSON: creatorContextJSON},
	}
	entries := make([]imageNoteEntry, 0, len(images))
	for _, img := range images {
		var entry imageNoteEntry
		entry.FileID = img.FileID
		entry.Width = img.Width
		entry.Height = img.Height
		entry.Metadata.Source = -1
		extra, err := marshalCompact(map[string]any{
			"mimeType": img.MimeType,
			"image_metadata": map[string]any{
				"bg_color":    "",
				"origin_size": float64(img.Size) / 1024,
			},
		})
		if err != nil {
			return nil, err
		}
		entry.ExtraInfoJSON = string(extra)
		entries = append(entries, entry)
	}
	return marshalCompact(imageNotePayload{
		Common:    common,
		ImageInfo: &imageNoteInfo{Images: entries},
		VideoInfo: nil,
	})
}

type videoMetadata struct {
	Width      int
	Height     int
	DurationMs int
	FrameRate  float64
}

func parseFraction(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0/0" {
		return 0
	}
	if num, den, ok := strings.Cut(raw, "/"); ok {
		n, err1 := strconv.ParseFloat(num, 64)
		d, err2 := strconv.ParseFloat(den, 64)
		if err1 == nil && err2 == nil && d != 0 {
			return n / d
		}
		return 0
	}
	f, _ := strconv.ParseFloat(raw, 64)
	return f
}

func probeVideo(ctx context.Context, path string) (videoMetadata, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height,avg_frame_rate:format=duration", "-of", "json", path).Output()
	if err != nil {
		return videoMetadata{}, fmt.Errorf("video notes need ffprobe (ffmpeg) installed: %w", err)
	}
	var raw struct {
		Streams []struct {
			Width        int    `json:"width"`
			Height       int    `json:"height"`
			AvgFrameRate string `json:"avg_frame_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return videoMetadata{}, fmt.Errorf("decode ffprobe output: %w", err)
	}
	if len(raw.Streams) == 0 {
		return videoMetadata{}, fmt.Errorf("ffprobe found no video stream in %s", filepath.Base(path))
	}
	duration, _ := strconv.ParseFloat(strings.TrimSpace(raw.Format.Duration), 64)
	return videoMetadata{
		Width:      raw.Streams[0].Width,
		Height:     raw.Streams[0].Height,
		DurationMs: int(duration * 1000),
		FrameRate:  parseFraction(raw.Streams[0].AvgFrameRate),
	}, nil
}

func extractVideoCover(ctx context.Context, videoPath string) (string, error) {
	dir, err := os.MkdirTemp("", "xhs-cover-")
	if err != nil {
		return "", err
	}
	cover := filepath.Join(dir, "cover.jpg")
	out, err := exec.CommandContext(ctx, "ffmpeg", "-y", "-loglevel", "error",
		"-i", videoPath, "-frames:v", "1", "-q:v", "2", cover).CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("extract video cover with ffmpeg: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return cover, nil
}

func buildVideoNotePayload(title, desc string, video uploadedImage, meta videoMetadata, cover uploadedImage) ([]byte, error) {
	videoMeta := map[string]any{
		"bitrate":                  nil,
		"colour_primaries":         "BT.709",
		"duration":                 meta.DurationMs,
		"format":                   "AVC",
		"frame_rate":               meta.FrameRate,
		"height":                   meta.Height,
		"matrix_coefficients":      "BT.709",
		"rotation":                 0,
		"transfer_characteristics": "BT.709",
		"width":                    meta.Width,
	}
	audioMeta := map[string]any{
		"bitrate":       nil,
		"channels":      2,
		"duration":      meta.DurationMs,
		"format":        "AAC",
		"sampling_rate": 48000,
	}
	durationSeconds := float64(meta.DurationMs) / 1000
	payload := map[string]any{
		"common": noteCommon{
			Type:          "video",
			Title:         title,
			Desc:          desc,
			Source:        creatorNoteSource,
			BusinessBinds: creatorVideoBusinessBinds,
			Ats:           []any{},
			HashTag:       []any{},
			PrivacyInfo:   notePrivacyInfo{OpType: 1, Type: 0, UserIDs: []any{}},
			GoodsInfo:     map[string]any{},
			BizRelations:  []any{},
			CapaTraceInfo: noteCapaTrace{ContextJSON: creatorContextJSON},
		},
		"image_info": nil,
		"video_info": map[string]any{
			"fileid":             video.FileID,
			"file_id":            video.FileID,
			"format_width":       meta.Width,
			"format_height":      meta.Height,
			"video_preview_type": "",
			"composite_metadata": map[string]any{
				"video": videoMeta,
				"audio": audioMeta,
			},
			"timelines": []any{},
			"cover": map[string]any{
				"fileid":  cover.FileID,
				"file_id": cover.FileID,
				"height":  cover.Height,
				"width":   cover.Width,
				"frame": map[string]any{
					"ts":             0,
					"is_user_select": false,
					"is_upload":      false,
				},
				"stickers":        map[string]any{"version": 2, "neptune": []any{}},
				"fonts":           []any{},
				"extra_info_json": creatorCoverExtra,
			},
			"chapters":          []any{},
			"summary":           "",
			"chapter_sync_text": false,
			"segments": map[string]any{
				"count":      1,
				"need_slice": false,
				"items": []any{map[string]any{
					"mute":         0,
					"speed":        1,
					"start":        0,
					"duration":     durationSeconds,
					"transcoded":   0,
					"media_source": 1,
					"original_metadata": map[string]any{
						"video": videoMeta,
						"audio": audioMeta,
					},
				}},
			},
			"entrance":               "web",
			"pk_cover_biz_relations": []any{},
		},
	}
	return marshalCompact(payload)
}

func (c *creatorAPI) publishNote(ctx context.Context, payload []byte) (Posted, error) {
	const api = "/web_api/sns/v2/note"
	var data struct {
		ID     string `json:"id"`
		NoteID string `json:"note_id"`
	}
	if _, err := c.do(ctx, http.MethodPost, creatorEdithHost, api, payload, &data); err != nil {
		return Posted{}, err
	}
	id := firstNonEmpty(data.ID, data.NoteID)
	url := ""
	if id != "" {
		url = "https://www.xiaohongshu.com/explore/" + id
	}
	return Posted{ID: id, URL: url}, nil
}

// classifyMedia splits local files into images and one video and rejects
// mixes or unsupported extensions before any network request is made.
func classifyMedia(media []string) (images []string, videos []string, err error) {
	for _, raw := range media {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, nil, fmt.Errorf("media %q: %w", p, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, nil, fmt.Errorf("media %q: %w", p, err)
		}
		if !info.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("media %q is not a regular file", p)
		}
		switch strings.ToLower(filepath.Ext(abs)) {
		case ".jpg", ".jpeg", ".png", ".gif":
			images = append(images, abs)
		case ".mp4", ".mov", ".m4v":
			videos = append(videos, abs)
		default:
			return nil, nil, fmt.Errorf("xiaohongshu media supports jpg/png/gif images or mp4/mov video (got %s)", filepath.Ext(abs))
		}
	}
	if len(images) == 0 && len(videos) == 0 {
		return nil, nil, fmt.Errorf("xiaohongshu notes need at least one image or one video")
	}
	if len(videos) > 0 && len(images) > 0 {
		return nil, nil, fmt.Errorf("a xiaohongshu note takes either images or one video, not both")
	}
	if len(videos) > 1 {
		return nil, nil, fmt.Errorf("a xiaohongshu video note takes one video")
	}
	if len(images) > 18 {
		return nil, nil, fmt.Errorf("a xiaohongshu image note supports at most 18 images")
	}
	return images, videos, nil
}

func imageInfo(path string) (uploadedImage, error) {
	file, err := os.Open(path)
	if err != nil {
		return uploadedImage{}, err
	}
	defer file.Close()
	cfg, _, err := image.DecodeConfig(file)
	if err != nil {
		return uploadedImage{}, fmt.Errorf("decode image %s: %w", filepath.Base(path), err)
	}
	info, err := file.Stat()
	if err != nil {
		return uploadedImage{}, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		switch ext {
		case ".jpg", ".jpeg":
			mimeType = "image/jpeg"
		case ".png":
			mimeType = "image/png"
		case ".gif":
			mimeType = "image/gif"
		}
	}
	return uploadedImage{Width: cfg.Width, Height: cfg.Height, Size: info.Size(), MimeType: mimeType}, nil
}

// CreatorPost publishes an image or video note through the Xiaohongshu creator
// API. The browser is only used to read the logged-in cookies; signing, upload
// and publishing are plain HTTP requests.
func (b *Browser) CreatorPost(ctx context.Context, title, desc string, media []string) (Posted, error) {
	title = strings.TrimSpace(title)
	desc = strings.TrimSpace(desc)
	if title == "" {
		return Posted{}, fmt.Errorf("title is required")
	}
	if utf8.RuneCountInString(title) > 20 {
		return Posted{}, fmt.Errorf("xiaohongshu title supports at most 20 characters")
	}
	images, videos, err := classifyMedia(media)
	if err != nil {
		return Posted{}, err
	}
	api, err := b.newCreatorAPI(ctx)
	if err != nil {
		return Posted{}, err
	}
	var payload []byte
	if len(videos) > 0 {
		payload, err = api.prepareVideoNote(ctx, title, desc, videos[0])
	} else {
		payload, err = api.prepareImageNote(ctx, title, desc, images)
	}
	if err != nil {
		return Posted{}, err
	}
	posted, err := api.publishNote(ctx, payload)
	if err != nil {
		return Posted{}, err
	}
	posted.Title = title
	posted.Desc = desc
	return posted, nil
}

func (c *creatorAPI) prepareImageNote(ctx context.Context, title, desc string, paths []string) ([]byte, error) {
	infos := make([]uploadedImage, 0, len(paths))
	for _, path := range paths {
		img, err := imageInfo(path)
		if err != nil {
			return nil, err
		}
		infos = append(infos, img)
	}
	permits, err := c.permit(ctx, "image", len(paths))
	if err != nil {
		return nil, err
	}
	uploaded := make([]uploadedImage, 0, len(paths))
	for i, path := range paths {
		if _, err := c.upload(ctx, permits[i], path, infos[i].MimeType); err != nil {
			return nil, err
		}
		img := infos[i]
		img.FileID = permits[i].FileID
		uploaded = append(uploaded, img)
	}
	return buildImageNotePayload(title, desc, uploaded)
}

func (c *creatorAPI) prepareVideoNote(ctx context.Context, title, desc, path string) ([]byte, error) {
	meta, err := probeVideo(ctx, path)
	if err != nil {
		return nil, err
	}
	coverPath, err := extractVideoCover(ctx, path)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(filepath.Dir(coverPath))

	videoInfo, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	videoPermits, err := c.permit(ctx, "video", 1)
	if err != nil {
		return nil, err
	}
	if _, err := c.upload(ctx, videoPermits[0], path, mimeForExt(path, "video/mp4")); err != nil {
		return nil, err
	}
	video := uploadedImage{
		FileID: videoPermits[0].FileID, Width: meta.Width, Height: meta.Height,
		Size: videoInfo.Size(), MimeType: mimeForExt(path, "video/mp4"),
	}

	coverInfo, err := imageInfo(coverPath)
	if err != nil {
		return nil, err
	}
	coverPermits, err := c.permit(ctx, "image", 1)
	if err != nil {
		return nil, err
	}
	if _, err := c.upload(ctx, coverPermits[0], coverPath, coverInfo.MimeType); err != nil {
		return nil, err
	}
	cover := coverInfo
	cover.FileID = coverPermits[0].FileID
	return buildVideoNotePayload(title, desc, video, meta, cover)
}

func mimeForExt(path, fallback string) string {
	if m := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); m != "" {
		return m
	}
	return fallback
}
