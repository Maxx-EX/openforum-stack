# 安装器脚本

| 脚本 | 作用 |
|---|---|
| `installer/install.sh` | Linux 一键安装（Docker Compose） |
| `installer/install.ps1` | Windows（Docker Desktop）安装 |
| `installer/upgrade.sh` | 备份 → 拉取新版本 → 构建 → 启动 → 健康与冒烟检查 |
| `installer/backup.sh` | 数据库 + 上传 + 配置打包，附 sha256 清单 |
| `installer/restore.sh` | 校验并恢复备份 |
| `installer/rollback.sh` | 回到上一版本（代码层），数据回滚配合 `restore.sh` |

## install.sh 参数

```
--edition lite|standard|pro|full|enterprise|custom
--dir /opt/openforum          安装目录
--domain forum.example.com    站点域名
--admin-user / --admin-email / --admin-pass
--email                       证书通知邮箱
--repo / --ref                从 git 克隆而不是复制当前目录
--non-interactive             不做交互提问
--dry-run                     只打印计划
--skip-docker-check           跳过 Docker 检测（用于预演）
--no-nginx                    不部署 nginx 配置
```

退出码：`0` 成功；`1` 参数或依赖错误；`2` 安装过程中服务未通过健康检查。

## 行为保证

- 幂等：已存在 `.env` 时不会覆盖，除非显式 `--force`。
- 不写明文密钥到日志：只在文件内生成，`chmod 600`。
- 失败可回滚：任何步骤失败都保留现场日志在 `.run/install.log`。
- 升级前自动备份，备份失败则中止升级。

## Windows

`install.ps1` 需要 Docker Desktop 且启用 WSL2 后端；参数与 bash 版一致，
会生成 `.env`、执行 `docker compose up -d --build` 并轮询 `/api/v1/healthz`。
