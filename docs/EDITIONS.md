# 版本与模块

六个版本都是同一个二进制，区别只在 `editions/<name>/edition.yaml` 里开启的模块
与资源建议。切换版本不改代码、不重装，改清单后重启即可。

| 版本 | 模块数 | 适用 | 建议资源 |
|---|---|---|---|
| lite | 9 | 个人博客、单机小站 | 1 核 / 1 GB |
| standard | 15 | 小型社区、论坛 | 2 核 / 2 GB |
| pro | 20 | 创作者社区（视频 + 认证 + AI） | 4 核 / 8 GB |
| full | 21 | 完整功能、多频道、市场 | 8 核 / 16 GB |
| enterprise | 21（`"*"`） | 多节点、S3、审计加固 | 16 核 / 32 GB |
| custom | 8 | 只保留论坛与账号，自行加模块 | 2 核 / 4 GB |

查询现装版本可用模块：

```bash
openforum editions --dir editions          # 校验所有清单
curl -s localhost:8080/api/v1/modules      # 当前实例实际开启的模块
```

清单校验规则（`internal/modules`）：

- `metadata.name` 必须与目录名一致；
- `modules.enabled` 支持显式列表或 `"*"`；
- 未知模块、重复模块、同时启用与禁用 → 直接报错，不会静默降级；
- `auth` 与 `system` 在任何版本都强制开启。

新增一个版本：复制任一目录 → 改名并改 `metadata.name` → 调整模块 →
`openforum editions` 验证 → 在 `deploy/compose/` 加同名 overlay。
