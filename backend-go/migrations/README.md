# SQL 迁移

AutoMigrate 负责建表与加列；这里放它表达不了的东西：扩展、生成列、部分索引、
只追加审计触发器。文件通过 `//go:embed` 编进二进制（`embed.go`），随版本一起发布。

## 命名与方言

```
0001_extensions_postgres.sql       仅 PostgreSQL
0005_indexes_sqlite.sql            仅 SQLite
0003_xxx.sql                       所有方言
```

前缀数字决定执行顺序；后缀 `_postgres` / `_sqlite` 决定适用方言，其余文件在所有
数据库上执行。

## 已包含

| 文件 | 作用 |
|---|---|
| 0001 | `pgcrypto`、`pg_trgm` 扩展 |
| 0002 | `posts.search_tsv` 生成列 + GIN 索引 + 标题 trigram 索引 |
| 0003 | 审计日志只追加触发器，并收回应用角色的 UPDATE/DELETE |
| 0004 | 热门路径部分索引（信息流、未读通知、会话消息、已发布视频） |
| 0005 | SQLite 等价的部分索引 |

## 执行机制

- `openforum migrate` 或服务启动时 `store.Migrate()` 触发。
- 每个文件一个事务；失败整体回滚，`schema_migrations.failed` 记录文件名。
- 已执行文件按 FNV-1a 校验和比对：**文件改动过会直接报错**，因为已发布的迁移不可变。
- 语句按顶层分号切分，正确处理 `$$ … $$` 函数体、字符串内分号与行注释。
- 记录表：

```sql
SELECT version, applied_at, duration FROM schema_migrations ORDER BY version;
```

## 新增一条

1. 取下一个序号，写 `0006_xxx.sql`（不要改历史文件）。
2. 本地 `go test ./internal/store/` 会在 SQLite 上跑一遍幂等性。
3. PostgreSQL 专用语法请在 PG 环境 `openforum migrate` 验证后再合并。
