# 升级与回滚

```bash
sudo bash installer/upgrade.sh --ref v1.1.0
```

步骤：备份 → 记录当前 revision 到 `.run/previous-revision` → `git fetch` 并
`checkout` 目标 tag → 重新构建镜像 → `up -d` → 健康检查 → 冒烟（登录、发帖、
列表）→ 成功。

失败时脚本不回滚数据（数据未被修改），只提示代码回滚命令：

```bash
sudo bash installer/rollback.sh            # 回到 previous-revision
sudo bash installer/rollback.sh --tag v1.0.3
```

## 兼容性

- 小版本（1.0.x）：可直接原地升级，AutoMigrate 只做增量。
- 次版本（1.x.0）：先看 `CHANGELOG` 的破坏性变更；涉及表结构删除的会放在
  大版本，并提供 `migrations/` 脚本。
- 大版本（2.0.0）：要求先升级到最新 1.x，再升 2.0。

## 升级窗口

- 静态资源带 hash，无缓存穿透问题；建议在低峰期执行。
- WebSocket 连接会断开，客户端自动重连（前端已实现指数退避）。
- 升级期间可先起新副本、健康后再切流量，实现零停机。
