# 单元测试分布

Go 单元测试与被测包同目录（`*_test.go`），不集中在此。当前覆盖：

- `backend-go/internal/modules`：版本清单解析、通配符、冲突与未知模块校验。
- `backend-go/internal/router`：健康检查、安装、发帖/评论、public_id 解析、
  模块开关、推送订阅、WebSocket 鉴权与 ping。

Python 测试在 `backend-python/tests/`（18 个用例，覆盖审核、摘要、标签、搜索）。

此目录用于放置未来抽取出来的纯函数级测试数据（fixtures）。
