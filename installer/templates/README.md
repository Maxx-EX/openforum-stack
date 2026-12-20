# 安装模板

- `openforum.service`：systemd unit（非 Docker 部署时托管二进制）。
- `nginx-site.conf.tpl`：安装器渲染域名与证书路径后写入 nginx。
- `env.production.tpl`：生产 `.env` 模板，安装器负责填充随机密钥。
