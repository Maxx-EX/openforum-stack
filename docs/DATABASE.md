# 数据库

## 表结构来源

Schema 有两层：

1. `backend-go/internal/model` 的 GORM 结构体，启动时 AutoMigrate 建表加列。
2. `backend-go/migrations/*.sql`，编译时嵌入二进制，启动时或 `openforum migrate`
   按文件名顺序执行，覆盖 AutoMigrate 做不到的部分：扩展、生成列、部分索引、
   只追加审计触发器。

执行记录在 `schema_migrations(version, checksum, applied_at, duration)`，
已发布文件被改动会直接报错（迁移不可变），因此回滚请用备份而不是改旧文件。

## 主要表

| 领域 | 表 |
|---|---|
| 身份 | `users`、`user_settings`、`sessions`、`oauth_accounts`、`verification_codes`、`roles`/`permissions` |
| 内容 | `posts`、`comments`、`categories`、`tags`(JSON 于 posts)、`reports`、`sensitive_words` |
| 社区 | `follows`、`follow_requests`、`blocks`、`channels`、`channel_subscriptions` |
| 会话 | `conversations`、`conversation_members`、`messages`、`message_reads` |
| 视频 | `videos`、`video_assets`、`upload_sessions` |
| 运营 | `notifications`、`push_subscriptions`、`points_ledger`、`badges`、`user_badges`、`tasks`、`plans`、`orders`、`certifications` |
| 平台 | `system_settings`、`audit_logs`、`plugins`、`media_objects`、`install_steps` |

## 约定

- 主键 `id`（自增 `uint64`）+ `public_id`（UUID），对外只暴露 `public_id` 或数字 id 二选一，内部关联用 `id`。
- 软删除统一用 `deleted_at`；删除用户内容时保留审计痕迹。
- 时间统一 UTC 存储，展示按 `app.timezone` 转换。
- JSON 字段（`tags`、`benefits`、`prefs`）以 TEXT 存储，读取时在 service 层解析。
- 金额一律整数分（`price_cents`），避免浮点误差。

## PostgreSQL 生产建议

```sql
CREATE EXTENSION IF NOT EXISTS pgcrypto;   -- gen_random_uuid()
CREATE EXTENSION IF NOT EXISTS pg_trgm;    -- 模糊搜索
-- 全文检索列（可选，替代 LIKE 扫描）
ALTER TABLE posts ADD COLUMN IF NOT EXISTS search_tsv tsvector
  GENERATED ALWAYS AS (to_tsvector('simple', coalesce(title,'') || ' ' || coalesce(content_text,''))) STORED;
CREATE INDEX IF NOT EXISTS idx_posts_search ON posts USING GIN (search_tsv);
```

SQLite（`OF_DB_DRIVER=sqlite`）只推荐用于单机小站与本地开发：无并发写扩展能力，
全文检索退化为 `LOWER(...) LIKE LOWER(?)`。

## 迁移与回滚

- 升级前 `installer/backup.sh` 会 `pg_dump` 并记录 `previous-revision`。
- `openforum migrate` 幂等，可重复执行。
- 回滚代码用 `installer/rollback.sh`；回滚数据用 `restore.sh`（会校验 sha256 后重建库）。
