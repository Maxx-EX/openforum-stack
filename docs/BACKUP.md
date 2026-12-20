# 备份

```bash
sudo bash installer/backup.sh                 # 输出到 /opt/openforum/backups/
sudo bash installer/backup.sh --out /mnt/nas  # 指定目录
```

## 备份内容

| 项 | 说明 |
|---|---|
| `db.sql.gz` | `pg_dump -Fc` 后 gzip（SQLite 则直接复制 db 文件） |
| `env` | `.env`（含密钥，务必离线保管） |
| `editions/` | 版本清单快照 |
| `uploads/` | 本地存储的上传文件与 HLS 切片 |
| `manifest.txt` | 各文件 sha256、版本号、时间 |

## 策略建议

- 每日全量 + 每小时 WAL 归档；至少保留 7 份日备、4 份周备。
- 备份文件加密（`age` 或 `gpg`）后再离开服务器。
- 每季度做一次恢复演练：`restore.sh` 到临时目录并抽查帖子、图片、登录。

## 只备份数据库

```bash
docker compose exec db pg_dump -U of -Fc openforum > openforum-$(date +%F).dump
```
