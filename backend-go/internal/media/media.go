// Package media implements the object storage abstraction used for avatars,
// attachments, videos and certification evidence.
package media

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/security"
)

// Local stores objects on disk and issues signed URLs.
type Local struct {
	dir    string
	secret []byte
	prefix string
}

// NewLocal creates a disk-backed store. baseURL is used to build absolute URLs.
func NewLocal(dir, secret, baseURL string) (*Local, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Local{dir: dir, secret: []byte(secret), prefix: strings.TrimRight(baseURL, "/")}, nil
}

// Driver returns "local".
func (l *Local) Driver() string { return "local" }

// Healthy verifies the directory is writable.
func (l *Local) Healthy(ctx context.Context) error {
	f, err := os.CreateTemp(l.dir, ".health-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// Put writes an object atomically.
func (l *Local) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	path, err := security.SafeJoin(l.dir, key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(r, size+1)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// Delete removes an object.
func (l *Local) Delete(ctx context.Context, key string) error {
	path, err := security.SafeJoin(l.dir, key)
	if err != nil {
		return err
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// URL returns a signed, expiring URL.
func (l *Local) URL(key string, expiry time.Duration) string {
	if expiry <= 0 {
		expiry = 15 * time.Minute
	}
	exp := time.Now().Add(expiry).Unix()
	sig := l.sign(key, exp)
	return fmt.Sprintf("%s/files/%s?exp=%d&sig=%s", l.prefix, key, exp, sig)
}

// LocalPath exposes the on-disk path for direct serving / FFmpeg input.
func (l *Local) LocalPath(key string) (string, bool) {
	path, err := security.SafeJoin(l.dir, key)
	if err != nil {
		return "", false
	}
	return path, true
}

// Verify checks a signed URL.
func (l *Local) Verify(key, exp, sig string) bool {
	n, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || time.Now().Unix() > n {
		return false
	}
	want := l.sign(key, n)
	return hmac.Equal([]byte(want), []byte(sig))
}

func (l *Local) sign(key string, exp int64) string {
	mac := hmac.New(sha256.New, l.secret)
	mac.Write([]byte(fmt.Sprintf("%s|%d", key, exp)))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// MinIO stores objects in an S3 compatible bucket.
type MinIO struct {
	client  *minio.Client
	bucket  string
	public  string
	useSSL  bool
	endpoint string
}

// NewMinIO connects and ensures the bucket exists.
func NewMinIO(cfg config.StorageConfig) (*MinIO, error) {
	if cfg.Endpoint == "" || cfg.AccessKey == "" {
		return nil, errors.New("minio endpoint and credentials are required")
	}
	cli, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exists, err := cli.BucketExists(ctx, cfg.Bucket)
	if err != nil {
		return nil, fmt.Errorf("minio bucket check: %w", err)
	}
	if !exists {
		if err := cli.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{}); err != nil {
			return nil, fmt.Errorf("minio create bucket: %w", err)
		}
	}
	return &MinIO{client: cli, bucket: cfg.Bucket, public: strings.TrimRight(cfg.PublicURL, "/"),
		useSSL: cfg.UseSSL, endpoint: cfg.Endpoint}, nil
}

// Driver returns "minio".
func (m *MinIO) Driver() string { return "minio" }

// Healthy pings the bucket.
func (m *MinIO) Healthy(ctx context.Context) error {
	_, err := m.client.BucketExists(ctx, m.bucket)
	return err
}

// Put uploads an object.
func (m *MinIO) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := m.client.PutObject(ctx, m.bucket, key, r, size, minio.PutObjectOptions{ContentType: contentType})
	return err
}

// Delete removes an object.
func (m *MinIO) Delete(ctx context.Context, key string) error {
	return m.client.RemoveObject(ctx, m.bucket, key, minio.RemoveObjectOptions{})
}

// URL returns a presigned GET URL (or the public URL when configured).
func (m *MinIO) URL(key string, expiry time.Duration) string {
	if expiry <= 0 {
		expiry = 15 * time.Minute
	}
	if m.public != "" {
		return m.public + "/" + url.PathEscape(key)
	}
	u, err := m.client.PresignedGetObject(context.Background(), m.bucket, key, expiry, nil)
	if err != nil {
		return ""
	}
	return u.String()
}

// LocalPath is not available for MinIO.
func (m *MinIO) LocalPath(key string) (string, bool) { return "", false }

// New builds the store from configuration.
func New(cfg *config.Config, baseURL, secret string) (interface {
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Delete(ctx context.Context, key string) error
	URL(key string, expiry time.Duration) string
	LocalPath(key string) (string, bool)
	Driver() string
	Healthy(ctx context.Context) error
}, error) {
	switch cfg.Storage.Driver {
	case "minio":
		return NewMinIO(cfg.Storage)
	default:
		return NewLocal(cfg.Storage.Dir, secret, baseURL)
	}
}
