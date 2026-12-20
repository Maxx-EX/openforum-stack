# PostgreSQL 加固迁移

AutoMigrate 负责建表与加列，这里放它做不到的部分：扩展、部分索引、RLS、
审计触发器。文件按 `0001_xxx.sql`、`0002_xxx.sql` 命名，`openforum migrate`
会按版本号顺序执行并记录在 `schema_migrations` 表。

建议的最小集合：

- `0001_extensions.sql`：`pgcrypto`、`pg_trgm`
- `0002_search_index.sql`：`posts.search_tsv` 生成列 + GIN 索引
- `0003_audit_chain.sql`：审计日志追加写触发器（禁止 UPDATE/DELETE）
- `0004_rls.sql`：多租户场景下按 `tenant_id` 的行级安全策略
