-- Hot-path indexes. Partial indexes stay small because drafts and deleted rows
-- are excluded, which keeps the feed and notification badge queries cheap.
CREATE INDEX IF NOT EXISTS idx_posts_published_feed
  ON posts (pinned DESC, published_at DESC)
  WHERE status = 'published' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_notifications_unread
  ON notifications (user_id, created_at DESC)
  WHERE read_at IS NULL AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_messages_conversation
  ON messages (conversation_id, id DESC)
  WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_videos_published
  ON videos (published_at DESC)
  WHERE status = 'ready' AND deleted_at IS NULL;
