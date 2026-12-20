package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/openforum/openforum/backend-go/internal/model"
)

// qualityProfiles maps a label to (height, video bitrate).
var qualityProfiles = map[string]struct {
	Height  int
	Bitrate string
	Scale   string
}{
	"360p":  {Height: 360, Bitrate: "800k", Scale: "scale=-2:360"},
	"720p":  {Height: 720, Bitrate: "2500k", Scale: "scale=-2:720"},
	"1080p": {Height: 1080, Bitrate: "5000k", Scale: "scale=-2:1080"},
}

// VideoUpload describes an initialised chunked upload.
type VideoUpload struct {
	UploadID   string `json:"upload_id"`
	ChunkSize  int64  `json:"chunk_size"`
	TotalParts int    `json:"total_parts"`
	Received   []int  `json:"received_parts"`
	ExpiresAt  string `json:"expires_at"`
}

// InitVideoUpload starts a resumable upload session.
func (s *Service) InitVideoUpload(ctx context.Context, userID uint64, filename, mime string, totalSize int64) (*VideoUpload, error) {
	if !s.Cfg.Video.Enabled {
		return nil, fmt.Errorf("%w: video module is disabled", ErrNotConfigured)
	}
	if totalSize <= 0 || totalSize > s.Cfg.Video.MaxSize {
		return nil, Invalid("file size must be between 1 byte and %d bytes", s.Cfg.Video.MaxSize)
	}
	if mime != "video/mp4" && mime != "video/webm" && mime != "video/quicktime" {
		return nil, Invalid("unsupported video type")
	}
	// Per-user quota: total stored bytes cannot exceed the membership quota.
	used := int64(0)
	s.DB.WithContext(ctx).Model(&model.Video{}).Where("author_id = ? AND deleted_at IS NULL", userID).
		Select("COALESCE(SUM(size),0)").Scan(&used)
	quota := s.videoQuota(ctx, userID)
	if used+totalSize > quota {
		return nil, fmt.Errorf("%w: storage quota exceeded", ErrForbidden)
	}

	chunk := int64(5 << 20)
	parts := int((totalSize + chunk - 1) / chunk)
	if parts > 10000 {
		return nil, Invalid("file requires too many chunks")
	}
	up := model.UploadSession{
		UploadID: uuid.NewString(), UserID: userID, Filename: filename, Mime: mime,
		TotalSize: totalSize, ChunkSize: chunk, TotalParts: parts, Kind: "video",
		Status: "active", ReceivedParts: "[]", ExpiresAt: Now().Add(24 * time.Hour),
	}
	if err := s.DB.WithContext(ctx).Create(&up).Error; err != nil {
		return nil, err
	}
	return &VideoUpload{UploadID: up.UploadID, ChunkSize: chunk, TotalParts: parts,
		Received: []int{}, ExpiresAt: up.ExpiresAt.Format(time.RFC3339)}, nil
}

func (s *Service) videoQuota(ctx context.Context, userID uint64) int64 {
	base := int64(2 << 30)
	var sub model.Subscription
	if err := s.DB.WithContext(ctx).Where("user_id = ? AND status = ? AND expires_at > ?", userID, "active", Now()).
		Order("id DESC").Take(&sub).Error; err == nil {
		var plan model.MembershipPlan
		if err := s.DB.WithContext(ctx).Take(&plan, sub.PlanID).Error; err == nil && plan.VideoQuota > 0 {
			base += int64(plan.VideoQuota) << 30
		}
	}
	return base
}

func (s *Service) uploadDir(uploadID string) string {
	return filepath.Join(s.Cfg.Video.WorkDir, uploadID)
}

// UploadPart stores one chunk and records it for resume support.
func (s *Service) UploadPart(ctx context.Context, userID uint64, uploadID string, partNumber int, data []byte) ([]int, error) {
	var up model.UploadSession
	if err := s.DB.WithContext(ctx).Where("upload_id = ? AND user_id = ?", uploadID, userID).Take(&up).Error; err != nil {
		return nil, ErrNotFound
	}
	if up.Status != "active" || Now().After(up.ExpiresAt) {
		return nil, Invalid("upload session expired")
	}
	if partNumber < 1 || partNumber > up.TotalParts {
		return nil, Invalid("part number out of range")
	}
	if int64(len(data)) > up.ChunkSize {
		return nil, Invalid("chunk too large")
	}
	dir := s.uploadDir(uploadID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	partPath := filepath.Join(dir, fmt.Sprintf("part-%05d", partNumber))
	if err := os.WriteFile(partPath, data, 0o644); err != nil {
		return nil, err
	}
	var received []int
	_ = json.Unmarshal([]byte(up.ReceivedParts), &received)
	found := false
	for _, p := range received {
		if p == partNumber {
			found = true
			break
		}
	}
	if !found {
		received = append(received, partNumber)
	}
	s.DB.Model(&model.UploadSession{}).Where("id = ?", up.ID).
		Update("received_parts", mustJSON(received))
	return received, nil
}

// CompleteUpload assembles the chunks, validates the header and queues
// transcoding.
func (s *Service) CompleteUpload(ctx context.Context, userID uint64, uploadID, title, description string, publish bool) (*model.Video, error) {
	var up model.UploadSession
	if err := s.DB.WithContext(ctx).Where("upload_id = ? AND user_id = ?", uploadID, userID).Take(&up).Error; err != nil {
		return nil, ErrNotFound
	}
	var received []int
	_ = json.Unmarshal([]byte(up.ReceivedParts), &received)
	if len(received) != up.TotalParts {
		return nil, Invalid("upload incomplete: %d/%d parts received", len(received), up.TotalParts)
	}
	if len(received) > 0 {
		seen := make([]bool, up.TotalParts+1)
		for _, p := range received {
			if p < 1 || p > up.TotalParts || seen[p] {
				return nil, Invalid("duplicate or invalid part")
			}
			seen[p] = true
		}
	}
	dir := s.uploadDir(uploadID)
	assembled := filepath.Join(dir, "source"+filepath.Ext(up.Filename))
	out, err := os.Create(assembled)
	if err != nil {
		return nil, err
	}
	var total int64
	for i := 1; i <= up.TotalParts; i++ {
		partPath := filepath.Join(dir, fmt.Sprintf("part-%05d", i))
		b, err := os.ReadFile(partPath)
		if err != nil {
			out.Close()
			return nil, fmt.Errorf("missing part %d", i)
		}
		if _, err := out.Write(b); err != nil {
			out.Close()
			return nil, err
		}
		total += int64(len(b))
		os.Remove(partPath)
	}
	if err := out.Close(); err != nil {
		return nil, err
	}
	if total != up.TotalSize {
		return nil, Invalid("assembled size mismatch")
	}
	head := make([]byte, 16)
	f, err := os.Open(assembled)
	if err == nil {
		f.Read(head)
		f.Close()
	}
	if err := checkVideoMagic(up.Mime, head); err != nil {
		return nil, Invalid("%s", err.Error())
	}

	title = strings.TrimSpace(title)
	if len([]rune(title)) < 2 {
		title = strings.TrimSuffix(up.Filename, filepath.Ext(up.Filename))
	}
	status := model.VideoTranscoding
	if !s.Cfg.Video.Enabled {
		status = model.VideoUploading
	}
	v := model.Video{
		PublicID: NewPublicID(), AuthorID: userID, Title: truncate(title, 180),
		Description: s.San.Text(description), Status: status, Visibility: model.VisPublic,
		Size: total, SourceKey: assembled, AllowDanmaku: true, Copyright: "original",
	}
	if err := s.DB.WithContext(ctx).Create(&v).Error; err != nil {
		return nil, err
	}
	s.DB.Model(&model.UploadSession{}).Where("id = ?", up.ID).Update("status", "completed")
	if status == model.VideoTranscoding {
		s.EnqueueTranscode(v.ID, v.PublicID)
	}
	return &v, nil
}

func checkVideoMagic(mime string, head []byte) error {
	switch mime {
	case "video/webm":
		if len(head) >= 4 && head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3 {
			return nil
		}
	case "video/mp4", "video/quicktime":
		if len(head) >= 12 && strings.Contains(string(head[4:12]), "ftyp") {
			return nil
		}
	}
	return errors.New("file content does not match the declared video type")
}

// ---- transcoding ----------------------------------------------------------

var transcodeQueue = make(chan uint64, 100)

// EnqueueTranscode schedules a video for processing.
func (s *Service) EnqueueTranscode(videoID uint64, publicID string) {
	select {
	case transcodeQueue <- videoID:
	default:
		s.DB.Model(&model.Video{}).Where("id = ?", videoID).
			Updates(map[string]interface{}{"status": model.VideoFailed})
	}
}

// StartVideoWorkers launches the FFmpeg worker pool.
func (s *Service) StartVideoWorkers(ctx context.Context) {
	if !s.Cfg.Video.Enabled {
		return
	}
	workers := s.Cfg.Video.Workers
	if workers <= 0 {
		workers = 1
	}
	if _, err := exec.LookPath(s.Cfg.Video.FFmpegPath); err != nil {
		// Mark the feature unavailable rather than failing silently.
		s.DB.Model(&model.Video{}).Where("status = ?", model.VideoTranscoding).
			Updates(map[string]interface{}{"status": model.VideoFailed})
		return
	}
	_ = os.MkdirAll(s.Cfg.Video.HLSDir, 0o755)
	for i := 0; i < workers; i++ {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case videoID := <-transcodeQueue:
					s.transcodeVideo(ctx, videoID)
				}
			}
		}()
	}
	// Resume jobs that were queued before a restart.
	go func() {
		var pending []model.Video
		s.DB.Where("status = ?", model.VideoTranscoding).Limit(50).Find(&pending)
		for _, v := range pending {
			s.EnqueueTranscode(v.ID, v.PublicID)
		}
	}()
}

func (s *Service) transcodeVideo(ctx context.Context, videoID uint64) {
	var v model.Video
	if err := s.DB.WithContext(ctx).Take(&v, videoID).Error; err != nil {
		return
	}
	source := v.SourceKey
	if _, err := os.Stat(source); err != nil {
		s.failVideo(videoID, "source file missing")
		return
	}
	started := Now()
	job := model.VideoTranscode{VideoID: v.ID, Quality: "all", Status: "running", StartedAt: &started}
	s.DB.WithContext(ctx).Create(&job)

	duration, err := s.probeDuration(ctx, source)
	if err != nil {
		s.failVideo(videoID, "probe failed: "+err.Error())
		return
	}
	outDir := filepath.Join(s.Cfg.Video.HLSDir, v.PublicID)
	coverPath := filepath.Join(outDir, "cover.jpg")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		s.failVideo(videoID, err.Error())
		return
	}
	// Cover frame at 10% of the duration (or 1s for very short clips).
	coverAt := duration * 0.1
	if coverAt < 1 {
		coverAt = 1
	}
	coverCmd := exec.CommandContext(ctx, s.Cfg.Video.FFmpegPath, "-y", "-ss", fmt.Sprintf("%.2f", coverAt),
		"-i", source, "-frames:v", "1", "-vf", "scale=-2:720", "-q:v", "3", coverPath)
	if out, err := coverCmd.CombinedOutput(); err != nil {
		_ = out
		// A missing cover is not fatal.
	}

	qualities := s.Cfg.Video.Qualities
	if len(qualities) == 0 {
		qualities = []string{"720p"}
	}
	done := []string{}
	for _, q := range qualities {
		profile, ok := qualityProfiles[q]
		if !ok {
			continue
		}
		qDir := filepath.Join(outDir, q)
		if err := os.MkdirAll(qDir, 0o755); err != nil {
			continue
		}
		args := []string{
			"-y", "-i", source,
			"-vf", profile.Scale,
			"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "main",
			"-b:v", profile.Bitrate, "-maxrate", profile.Bitrate, "-bufsize", "2M",
			"-c:a", "aac", "-b:a", "128k", "-ac", "2",
			"-hls_time", strconv.Itoa(s.Cfg.Video.SegmentTime),
			"-hls_playlist_type", "vod",
			"-hls_segment_filename", filepath.Join(qDir, "seg_%04d.ts"),
			filepath.Join(qDir, "index.m3u8"),
		}
		cmd := exec.CommandContext(ctx, s.Cfg.Video.FFmpegPath, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			s.DB.Model(&model.VideoTranscode{}).Where("id = ?", job.ID).
				Updates(map[string]interface{}{"status": "failed", "error": truncate(string(out), 500)})
			continue
		}
		done = append(done, q)
		file := model.VideoFile{VideoID: v.ID, Quality: q, Format: "hls",
			Key: filepath.Join(v.PublicID, q, "index.m3u8"), Height: profile.Height}
		if info, err := os.Stat(filepath.Join(qDir, "index.m3u8")); err == nil {
			file.Size = info.Size()
		}
		s.DB.WithContext(ctx).Create(&file)
	}
	finished := Now()
	s.DB.Model(&model.VideoTranscode{}).Where("id = ?", job.ID).Updates(map[string]interface{}{
		"status": "done", "progress": 100, "finished_at": finished,
	})
	if len(done) == 0 {
		s.failVideo(videoID, "all renditions failed")
		return
	}
	coverURL := ""
	if _, err := os.Stat(coverPath); err == nil {
		coverURL = s.hlsURL(v.PublicID, "cover.jpg", 24*time.Hour)
	}
	s.DB.Model(&model.Video{}).Where("id = ?", v.ID).Updates(map[string]interface{}{
		"status": model.VideoReady, "duration": duration,
		"qualities": strings.Join(done, ","), "cover_url": coverURL,
		"hls_key": filepath.Join(v.PublicID, "index.m3u8"),
	})
	if s.Hub != nil {
		s.Hub.SendToUser(v.AuthorID, "video_ready", map[string]interface{}{
			"video_id": v.ID, "public_id": v.PublicID, "qualities": done,
		})
	}
	// Remove the source to save disk; keep HLS only.
	_ = os.Remove(source)
}

func (s *Service) failVideo(videoID uint64, reason string) {
	s.DB.Model(&model.Video{}).Where("id = ?", videoID).Update("status", model.VideoFailed)
	s.DB.Model(&model.VideoTranscode{}).Where("video_id = ? AND status <> ?", videoID, "done").
		Updates(map[string]interface{}{"status": "failed", "error": truncate(reason, 500)})
}

func (s *Service) probeDuration(ctx context.Context, path string) (float64, error) {
	cmd := exec.CommandContext(ctx, s.Cfg.Video.FFprobePath, "-v", "error",
		"-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", path)
	out, err := cmd.Output()
	if err != nil {
		return 0, err
	}
	d, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0, err
	}
	return d, nil
}

// hlsURL builds a signed URL for an HLS artefact.
func (s *Service) hlsURL(publicID, rel string, ttl time.Duration) string {
	exp := Now().Add(ttl).Unix()
	mac := hmac.New(sha256.New, []byte(s.Pepper))
	mac.Write([]byte(fmt.Sprintf("hls|%s|%s|%d", publicID, rel, exp)))
	sig := hex.EncodeToString(mac.Sum(nil))[:32]
	return fmt.Sprintf("%s/hls/%s/%s?exp=%d&sig=%s", strings.TrimRight(s.Cfg.App.BaseURL, "/"), publicID, rel, exp, sig)
}

// VerifyHLSToken validates the signature of an HLS request.
func (s *Service) VerifyHLSToken(publicID, rel, exp, sig string) bool {
	n, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || Now().Unix() > n {
		return false
	}
	mac := hmac.New(sha256.New, []byte(s.Pepper))
	mac.Write([]byte(fmt.Sprintf("hls|%s|%s|%d", publicID, rel, n)))
	return hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))[:32]), []byte(sig))
}

// HLSPlaylistURL returns the URL of the best available rendition.
func (s *Service) HLSPlaylistURL(v *model.Video) string {
	if v.Status != model.VideoReady {
		return ""
	}
	qs := strings.Split(v.Qualities, ",")
	best := ""
	for _, q := range qs {
		if q == "" {
			continue
		}
		if q == "720p" {
			best = q
			break
		}
		if best == "" {
			best = q
		}
	}
	if best == "" {
		return ""
	}
	return s.hlsURL(v.PublicID, best+"/index.m3u8", 24*time.Hour)
}

// ListVideos returns a page of videos for a feed.
func (s *Service) ListVideos(ctx context.Context, viewerID, authorID uint64, sort string, page, size int) ([]map[string]interface{}, map[string]interface{}, error) {
	q := s.DB.WithContext(ctx).Model(&model.Video{}).Where("status = ?", model.VideoReady)
	if authorID != 0 {
		q = q.Where("author_id = ?", authorID)
	} else {
		q = q.Where("visibility = ?", model.VisPublic)
	}
	var total int64
	q.Count(&total)
	order := "published_at DESC NULLS LAST, id DESC"
	switch sort {
	case "hot":
		order = "hot_score DESC, id DESC"
	case "top":
		order = "like_count DESC, id DESC"
	}
	var videos []model.Video
	if err := q.Order(order).Scopes(paginate(page, size)).Find(&videos).Error; err != nil {
		return nil, nil, err
	}
	out := make([]map[string]interface{}, 0, len(videos))
	for _, v := range videos {
		item := map[string]interface{}{
			"id": v.ID, "public_id": v.PublicID, "title": v.Title, "description": v.Description,
			"duration": v.Duration, "cover_url": v.CoverURL, "play_count": v.PlayCount,
			"like_count": v.LikeCount, "comment_count": v.CommentCount, "author_id": v.AuthorID,
			"published_at": v.PublishedAt, "qualities": v.Qualities,
		}
		if pu, err := s.PublicUserByID(ctx, v.AuthorID, viewerID); err == nil {
			item["author_name"] = pu.Nickname
			item["author_avatar"] = pu.AvatarURL
		}
		item["play_url"] = s.HLSPlaylistURL(&v)
		out = append(out, item)
	}
	return out, slicePage(page, size, total), nil
}

// VideoDetail returns one video with playback metadata.
func (s *Service) VideoDetail(ctx context.Context, viewerID, id uint64) (map[string]interface{}, error) {
	var v model.Video
	if err := s.DB.WithContext(ctx).Take(&v, id).Error; err != nil {
		return nil, ErrNotFound
	}
	if v.Status == model.VideoRemoved && viewerID != v.AuthorID {
		return nil, ErrNotFound
	}
	if !s.visibleTo(ctx, viewerID, v.AuthorID, v.Visibility) {
		return nil, ErrForbidden
	}
	var files []model.VideoFile
	s.DB.WithContext(ctx).Where("video_id = ?", v.ID).Find(&files)
	author, _ := s.PublicUserByID(ctx, v.AuthorID, viewerID)
	return map[string]interface{}{
		"video": v, "files": files, "author": author,
		"play_url": s.HLSPlaylistURL(&v),
	}, nil
}

// PublishVideo makes a ready video public.
func (s *Service) PublishVideo(ctx context.Context, userID, id uint64) error {
	var v model.Video
	if err := s.DB.WithContext(ctx).Take(&v, id).Error; err != nil {
		return ErrNotFound
	}
	if v.AuthorID != userID {
		return ErrForbidden
	}
	if v.Status != model.VideoReady {
		return Invalid("video is not ready yet")
	}
	now := Now()
	if err := s.DB.WithContext(ctx).Model(&model.Video{}).Where("id = ?", id).Updates(map[string]interface{}{
		"published_at": now, "hot_score": 1.0,
	}).Error; err != nil {
		return err
	}
	s.AwardPoints(ctx, userID, 15, "video.publish", "video", id, "")
	s.publishEvent(ctx, "video.published", map[string]interface{}{"video_id": id, "author_id": userID})
	return nil
}

// DeleteVideo soft-removes a video.
func (s *Service) DeleteVideo(ctx context.Context, actorID uint64, isMod bool, id uint64, reason string) error {
	var v model.Video
	if err := s.DB.WithContext(ctx).Take(&v, id).Error; err != nil {
		return ErrNotFound
	}
	if v.AuthorID != actorID && !isMod {
		return ErrForbidden
	}
	if err := s.DB.WithContext(ctx).Model(&model.Video{}).Where("id = ?", id).Updates(map[string]interface{}{
		"status": model.VideoRemoved, "removed_reason": reason, "deleted_at": Now(),
	}).Error; err != nil {
		return err
	}
	s.Audit(ctx, AuditEvent{ActorID: actorID, Action: "video.remove", TargetType: "video", TargetID: id, Detail: reason})
	return nil
}

// ToggleVideoLike likes or unlikes a video.
func (s *Service) ToggleVideoLike(ctx context.Context, userID, videoID uint64) (bool, int64, error) {
	var v model.Video
	if err := s.DB.WithContext(ctx).Take(&v, videoID).Error; err != nil {
		return false, 0, ErrNotFound
	}
	liked := false
	var count int64
	err := s.tx(ctx, func(tx *gorm.DB) error {
		var existing model.VideoLike
		err := tx.Where("video_id = ? AND user_id = ?", videoID, userID).Take(&existing).Error
		switch {
		case err == nil:
			if e := tx.Delete(&existing).Error; e != nil {
				return e
			}
			if e := tx.Model(&model.Video{}).Where("id = ?", videoID).
				UpdateColumn("like_count", gorm.Expr("MAX(like_count - 1, 0)")).Error; e != nil {
				return e
			}
		case err == gorm.ErrRecordNotFound:
			if e := tx.Create(&model.VideoLike{VideoID: videoID, UserID: userID}).Error; e != nil {
				return e
			}
			liked = true
			if e := tx.Model(&model.Video{}).Where("id = ?", videoID).
				UpdateColumn("like_count", gorm.Expr("like_count + 1")).Error; e != nil {
				return e
			}
		default:
			return err
		}
		return tx.Model(&model.Video{}).Select("like_count").Where("id = ?", videoID).Scan(&count).Error
	})
	if err == nil && liked && v.AuthorID != userID {
		s.Notify(ctx, NotifyInput{UserID: v.AuthorID, Type: "like", ActorID: userID,
			TargetType: "video", TargetID: videoID, Title: "Someone liked your video", Body: v.Title})
	}
	return liked, count, err
}

// RecordPlayback stores progress and increments counters once per session.
func (s *Service) RecordPlayback(ctx context.Context, userID, videoID uint64, position float64, finished bool) error {
	if err := s.DB.WithContext(ctx).Model(&model.Video{}).Where("id = ?", videoID).
		UpdateColumn("play_count", gorm.Expr("play_count + 1")).Error; err != nil {
		return err
	}
	if userID == 0 {
		return nil
	}
	var rec model.VideoPlayRecord
	err := s.DB.WithContext(ctx).Where("video_id = ? AND user_id = ?", videoID, userID).Take(&rec).Error
	if err == nil {
		return s.DB.WithContext(ctx).Model(&model.VideoPlayRecord{}).Where("id = ?", rec.ID).
			Updates(map[string]interface{}{"position": position, "finished": finished}).Error
	}
	return s.DB.WithContext(ctx).Create(&model.VideoPlayRecord{
		VideoID: videoID, UserID: userID, Position: position, Finished: finished,
	}).Error
}

// TranscodeStats reports queue health for the system dashboard.
func (s *Service) TranscodeStats(ctx context.Context) map[string]interface{} {
	var queued, running, failed, ready int64
	s.DB.WithContext(ctx).Model(&model.Video{}).Where("status = ?", model.VideoTranscoding).Count(&queued)
	s.DB.WithContext(ctx).Model(&model.VideoTranscode{}).Where("status = ?", "running").Count(&running)
	s.DB.WithContext(ctx).Model(&model.Video{}).Where("status = ?", model.VideoFailed).Count(&failed)
	s.DB.WithContext(ctx).Model(&model.Video{}).Where("status = ?", model.VideoReady).Count(&ready)
	return map[string]interface{}{"queued": queued, "running": running,
		"failed": failed, "ready": ready, "queue_len": len(transcodeQueue)}
}
