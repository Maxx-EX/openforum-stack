# 集成测试

跨进程、跨组件的端到端用例。当前主力是 `tests/smoke.sh`（对运行中的实例做
HTTP 冒烟）与 `backend-go/internal/router/*_test.go`（进程内全栈：安装 → 登录
→ 发帖 → 评论 → 模块开关 → WebSocket）。

新增用例建议：

1. 需要真实数据库/Redis 的场景放这里，用 `docker compose -f deploy/compose/base.yml` 起依赖。
2. 每个用例自带清理，避免污染共享库。
3. CI 里由 `.github/workflows/ci.yml` 的 `smoke` job 执行。
