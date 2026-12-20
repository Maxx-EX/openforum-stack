# PostgreSQL 附加配置

放置生产环境需要的初始化 SQL 与参数：

- `init/001-extensions.sql`：镜像首次启动时执行的扩展创建（挂载到 `/docker-entrypoint-initdb.d`）。
- `postgresql.conf.d/10-openforum.conf`：`shared_buffers`、`work_mem`、`max_connections` 建议值。
- 备份策略见 `docs/BACKUP.md`；WAL 归档目录需单独挂载。

默认 Compose 已配置健康检查与 10 MB × 3 的日志轮转，容量规划见
`docs/RESOURCE_REQUIREMENTS.md`。
