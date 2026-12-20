# 恢复

```bash
sudo bash installer/restore.sh /opt/openforum/backups/openforum-2026-12-20.tar.gz
```

## 流程

1. 校验 `manifest.txt` 中每个文件的 sha256，任一不符立即中止。
2. 停止 `api` 与 `ai` 容器（保留 `db`）。
3. 重建数据库：`dropdb --if-exists` → `createdb` → `pg_restore`。
4. 解包 `uploads/` 与 `editions/`，恢复 `.env`（权限 600）。
5. 启动容器并轮询 `/api/v1/healthz`；失败则保留现场并提示日志位置。

## 注意

- 恢复到**不同域名**时，先改 `OF_APP_BASE_URL` 再启动，否则媒体签名失效。
- 恢复会覆盖现有数据，脚本会二次确认；非交互需显式 `--yes`。
- 跨大版本恢复后先跑 `openforum migrate`，再启动 API。
