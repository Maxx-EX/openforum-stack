# Plugin SDK（服务端）

OpenForum 的插件是**服务端**进程，通过签名 HTTP 回调交互。没有客户端 SDK，
也没有原生包需要分发——插件不会进入浏览器。

```
plugin-sdk/
├── examples/digest-bot/   # 40 行 Python 示例：订阅 post.created 并汇总
├── templates/             # plugin.json 模板
└── docs/                  # 事件与权限参考
```

## 事件签名

OpenForum 发送事件时带 `X-OpenForum-Signature: hex(hmac_sha256(secret, body))`，
插件必须校验。secret 在安装插件时生成，后台只显示一次。

## 权限申请

在 `plugin.json` 的 `permissions` 里声明，管理员在后台逐项批准；未批准的调用
返回 `40301`。权限清单见 `docs/PLUGINS.md`。

## 回调约束

- 3 秒超时（`timeout_ms` 可调，上限 10 秒），超时视为失败并记录。
- 失败 5 次后自动禁用插件，后台可手动重新启用。
- 只推送已订阅的事件，负载不超过 64 KB。
