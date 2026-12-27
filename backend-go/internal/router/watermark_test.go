package router_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// TestWatermarkPreferencesAndUpload covers the "my images may carry a mark"
// feature: the author picks off / their name / their site ID, and the choice is
// baked into the stored JPEG/PNG (not just drawn by the browser).
func TestWatermarkPreferencesAndUpload(t *testing.T) {
	e := newEnv(t)
	e.install()
	alice := e.registerUser("wmarkalice", "wmarkalice@example.com")

	var prefs struct {
		WatermarkMode string   `json:"watermark_mode"`
		WatermarkName string   `json:"watermark_name"`
		WatermarkID   string   `json:"watermark_id"`
		Choices       []string `json:"choices"`
		Supported     bool     `json:"supported"`
	}
	e.decode(e.must("GET", "/api/v1/me/preferences", alice, nil, 0), &prefs)
	if prefs.WatermarkMode != "name" {
		t.Fatalf("default watermark mode = %q, want name", prefs.WatermarkMode)
	}
	if !prefs.Supported {
		t.Fatal("watermark font unavailable even though one is embedded")
	}
	if !strings.HasPrefix(prefs.WatermarkID, "OF-") || len(prefs.WatermarkID) != 11 {
		t.Fatalf("site code looks wrong: %q", prefs.WatermarkID)
	}
	if len(prefs.Choices) != 3 {
		t.Fatalf("choices = %v", prefs.Choices)
	}

	// Switching to the ID mark sticks.
	e.decode(e.must("PUT", "/api/v1/me/preferences", alice, map[string]any{"watermark_mode": "id"}, 0), &prefs)
	if prefs.WatermarkMode != "id" {
		t.Fatalf("mode not saved: %q", prefs.WatermarkMode)
	}
	e.must("PUT", "/api/v1/me/preferences", alice, map[string]any{"watermark_mode": "logo"}, 40002)

	// A normal upload now carries the mark.
	pngBytes := solidPNG(t, 700, 500)
	rec, env := e.uploadPNG(alice, "shot.png", pngBytes, "")
	if env.Code != 0 {
		t.Fatalf("upload failed: %s", rec.Body.String())
	}
	var up struct {
		URL       string `json:"url"`
		Size      int64  `json:"size"`
		Watermark string `json:"watermark"`
	}
	e.decode(env, &up)
	if !strings.HasPrefix(up.Watermark, "id:OF-") {
		t.Fatalf("upload did not record the mark: %q", up.Watermark)
	}

	// The stored object really is watermarked: re-upload with an explicit
	// override and compare byte sizes/pixels through the media database.
	rec2, env2 := e.uploadPNG(alice, "shot2.png", pngBytes, "off")
	if env2.Code != 0 {
		t.Fatalf("override upload failed: %s", rec2.Body.String())
	}
	var plain struct {
		Key       string `json:"key"`
		Size      int64  `json:"size"`
		Watermark string `json:"watermark"`
	}
	e.decode(env2, &plain)
	if plain.Watermark != "" {
		t.Fatalf("override off still marked: %q", plain.Watermark)
	}
	if plain.Size != int64(len(pngBytes)) {
		t.Fatalf("plain upload was re-encoded: %d vs %d", plain.Size, len(pngBytes))
	}

	// Read both stored files back through the local media store.
	markedBytes := e.readMedia(t, up.URL)
	if markedBytes == nil {
		t.Skip("media not served from local disk in this environment")
	}
	img, err := png.Decode(bytes.NewReader(markedBytes))
	if err != nil {
		t.Fatalf("stored image is not a decodable png: %v", err)
	}
	if img.Bounds().Dx() != 700 {
		t.Fatalf("width changed: %d", img.Bounds().Dx())
	}
	if !darkerThan(img, 680, 480) {
		t.Fatal("bottom-right mark missing from the stored file")
	}
}

func solidPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 230, G: 230, B: 230, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func darkerThan(img image.Image, x, y int) bool {
	r, _, _, _ := img.At(x, y).RGBA()
	return uint8(r>>8) < 200
}

func (e *env) uploadPNG(token, filename string, payload []byte, watermark string) (*httptest.ResponseRecorder, envelope) {
	e.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename)}
	h["Content-Type"] = []string{"image/png"}
	part, _ := w.CreatePart(h)
	_, _ = part.Write(payload)
	_ = w.WriteField("kind", "image")
	if watermark != "" {
		_ = w.WriteField("watermark", watermark)
	}
	w.Close()
	req := httptest.NewRequest("POST", "/api/v1/media", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("User-Agent", "openforum-test")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.engine.ServeHTTP(rec, req)
	var env envelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return rec, env
}

func (e *env) readMedia(t *testing.T, url string) []byte {
	t.Helper()
	key := url
	if i := strings.Index(url, "/files/"); i >= 0 {
		key = url[i+len("/files/"):]
	} else if i := strings.Index(url, "/media/"); i >= 0 {
		key = url[i+len("/media/"):]
	}
	if i := strings.IndexByte(key, '?'); i >= 0 {
		key = key[:i]
	}
	path, ok := e.svc.Media.LocalPath(key)
	if !ok {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read stored media %s: %v", path, err)
	}
	return data
}
