package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/watermark"
)

// UploadResult is what a successful upload returns to the client.
type UploadResult struct {
	Key       string `json:"key"`
	URL       string `json:"url"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	MediaID   uint64 `json:"media_id"`
	ExpiresIn int    `json:"expires_in"`
	Watermark string `json:"watermark,omitempty"`
}

// UploadMedia validates and stores one file, returning a signed URL.
//
// The client-supplied MIME type and filename are treated as untrusted hints:
// the real type is sniffed from the bytes and the stored extension follows the
// sniff, so an HTML/PHP/ELF payload renamed to .jpg is rejected here.
func (s *Service) UploadMedia(ctx context.Context, userID uint64, kind, filename, mime string, size int64, r io.Reader, watermarkOverride string) (*UploadResult, error) {
	limit := s.settingInt(ctx, "upload.max_size_mb", 32) << 20
	if size > limit {
		return nil, Invalid("file exceeds the %d MB limit", limit>>20)
	}
	if size <= 0 {
		return nil, Invalid("empty file")
	}
	up, err := sniffUpload(mime, r)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		kind = guessKind(up.mime)
	}
	if !up.kindMatches(kind) {
		return nil, Invalid("file content is not a valid %s upload", kind)
	}
	key := fmt.Sprintf("%s/%s/%s%s", kind, Now().Format("2006/01"),
		strings.ReplaceAll(NewPublicID(), "-", ""), up.ext)

	// Images may carry the author's mark. The choice is per upload (an override
	// in the form) or their saved preference; anything else streams through
	// untouched with zero extra memory.
	watermarkMode := s.watermarkModeFor(ctx, userID, watermarkOverride)
	storedSize := size
	if kind == "image" && watermarkMode != watermark.ModeOff && watermark.Supported(up.mime) {
		raw, err := io.ReadAll(io.LimitReader(up.reader, size+1))
		if err != nil {
			return nil, err
		}
		text := s.watermarkText(ctx, userID, watermarkMode)
		marked, outMime, err := watermark.Apply(raw, up.mime, text)
		if err == nil {
			raw, up.mime = marked, outMime
			storedSize = int64(len(raw))
		}
		sum := sha256.Sum256(raw)
		if err := s.Media.Put(ctx, key, bytes.NewReader(raw), storedSize, up.mime); err != nil {
			return nil, err
		}
		media := model.MediaObject{OwnerID: userID, Key: key, Mime: up.mime, Size: storedSize,
			SHA256: hex.EncodeToString(sum[:]), Kind: kind, Public: true,
			Watermark: describeWatermark(watermarkMode, text)}
		if err := s.DB.WithContext(ctx).Create(&media).Error; err != nil {
			return nil, err
		}
		return &UploadResult{Key: key, URL: s.Media.URL(key, 24*time.Hour), Mime: up.mime,
			Size: storedSize, MediaID: media.ID, ExpiresIn: 24 * 60 * 60,
			Watermark: media.Watermark}, nil
	}

	hasher := sha256.New()
	tee := io.TeeReader(io.LimitReader(up.reader, size), hasher)
	if err := s.Media.Put(ctx, key, tee, size, up.mime); err != nil {
		return nil, err
	}
	media := model.MediaObject{OwnerID: userID, Key: key, Mime: up.mime, Size: size,
		SHA256: hex.EncodeToString(hasher.Sum(nil)), Kind: kind, Public: true}
	if err := s.DB.WithContext(ctx).Create(&media).Error; err != nil {
		return nil, err
	}
	ttl := 24 * 60 * 60
	return &UploadResult{Key: key, URL: s.Media.URL(key, 24*time.Hour), Mime: up.mime,
		Size: size, MediaID: media.ID, ExpiresIn: ttl}, nil
}

func guessKind(mime string) string {
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	default:
		return "file"
	}
}
