package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/security"
)

// UploadResult is what a successful upload returns to the client.
type UploadResult struct {
	Key       string `json:"key"`
	URL       string `json:"url"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	MediaID   uint64 `json:"media_id"`
	ExpiresIn int    `json:"expires_in"`
}

var imageMimes = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true,
	"image/webp": true, "image/avif": true}
var fileMimes = map[string]bool{"application/pdf": true, "text/plain": true,
	"application/zip": true, "application/octet-stream": true}

// UploadMedia validates and stores one file, returning a signed URL.
func (s *Service) UploadMedia(ctx context.Context, userID uint64, kind, filename, mime string, size int64, r io.Reader) (*UploadResult, error) {
	limit := s.settingInt(ctx, "upload.max_size_mb", 32) << 20
	if size > limit {
		return nil, Invalid("file exceeds the %d MB limit", limit>>20)
	}
	if size <= 0 {
		return nil, Invalid("empty file")
	}
	if kind == "" {
		kind = guessKind(mime)
	}
	switch kind {
	case "image":
		if !imageMimes[mime] {
			return nil, Invalid("unsupported image type")
		}
	case "file":
		if !fileMimes[mime] && !strings.HasPrefix(mime, "text/") {
			return nil, Invalid("unsupported file type")
		}
	default:
		return nil, Invalid("invalid upload kind")
	}

	ext := filepath.Ext(filename)
	if len(ext) > 10 {
		ext = ""
	}
	key := fmt.Sprintf("%s/%s/%s%s", kind, Now().Format("2006/01"),
		strings.ReplaceAll(NewPublicID(), "-", ""), ext)
	hasher := sha256.New()
	tee := io.TeeReader(io.LimitReader(r, size), hasher)
	if err := s.Media.Put(ctx, key, tee, size, mime); err != nil {
		return nil, err
	}
	media := model.MediaObject{OwnerID: userID, Key: key, Mime: mime, Size: size,
		SHA256: hex.EncodeToString(hasher.Sum(nil)), Kind: kind, Public: true}
	if err := s.DB.WithContext(ctx).Create(&media).Error; err != nil {
		return nil, err
	}
	ttl := 24 * 60 * 60
	return &UploadResult{Key: key, URL: s.Media.URL(key, 24*time.Hour), Mime: mime,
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

// ValidateImageMagic checks the leading bytes of an image upload.
func ValidateImageMagic(mime string, head []byte) error {
	if !imageMimes[mime] {
		return fmt.Errorf("unsupported image type")
	}
	return security.CheckMagic(mime, head)
}
