-- SQLite equivalents (no extensions, no generated tsvector, no triggers on
-- system tables). Keeps local/dev installs fast without pretending to be PG.
CREATE INDEX IF NOT EXISTS idx_posts_published_feed
  ON posts (pinned DESC, published_at DESC)
  WHERE status = 'published' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_notifications_unread
  ON notifications (user_id, created_at DESC)
  WHERE read_at IS NULL AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_messages_conversation
  ON messages (conversation_id, id DESC);
