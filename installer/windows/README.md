# Windows 安装细节

- 需要 Docker Desktop（WSL2 后端）与 PowerShell 7+。
- `install.ps1` 与 bash 版参数一致；路径分隔符与权限模型不同，`.env` 用 ACL 限制为管理员可读。
- 反向代理推荐用 IIS ARR 或 Caddy；WebSocket 需在代理层显式开启。
