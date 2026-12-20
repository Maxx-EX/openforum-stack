# 部署辅助脚本

- `nginx-reload.sh`：校验并热加载 nginx 配置。
- `issue-cert.sh`：certbot 申请/续期证书。
- `wait-healthy.sh`：等待 `api` 健康后再继续发布流程。

这些脚本被 `installer/upgrade.sh` 复用；单独执行前请确认 `.env` 已就绪。
