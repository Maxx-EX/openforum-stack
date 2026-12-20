# Linux 安装细节

- 支持发行版：Debian 12+、Ubuntu 22.04+、Rocky/Alma 9+。
- 需要 systemd 管理 Docker（`systemctl enable --now docker`）。
- SELinux 开启时，挂载目录需 `chcon -Rt svirt_sandbox_file_t`。
- 默认安装到 `/opt/openforum`，服务名 `openforum.service`（可选 systemd unit 模板在此目录）。
