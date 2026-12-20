# PWA 与推送

OpenForum 不提供任何原生安装包。手机与桌面体验通过浏览器获得：

## 安装到主屏

- Android Chrome：地址栏菜单 →「安装应用」或「添加到主屏幕」。
- iOS Safari：分享 →「添加到主屏幕」（iOS 16.4+ 才支持 Web Push）。
- 桌面 Chrome/Edge：地址栏右侧安装图标。

`GET /manifest.webmanifest` 由后端按站点设置动态生成（名称、主题色、图标）；
`frontend/public/sw.js` 负责离线壳与静态缓存。

## 缓存策略

| 资源 | 策略 |
|---|---|
| 应用壳（`/`、`/offline.html`、图标） | 预缓存，离线可用 |
| 带 hash 的 `/assets/*` | cache-first |
| 页面导航 | network-first，失败回退 `/offline.html` |
| `/api/*`、`/ws`、`/hls/*` | 不缓存（实时数据不能陈旧） |

## Web Push

1. 后端生成 VAPID 密钥（安装向导自动执行，或 `openforum push-keys`）。
2. 前端 `GET /api/v1/push/key` 取公钥 → `pushManager.subscribe` →
   `POST /api/v1/push/subscribe` 保存 endpoint。
3. 产生通知时服务端向该用户所有订阅并发投递；404/410 自动清理，失败计数入库。
4. 用户在设置里关闭「推送」后不再投递（`notifications/prefs` 的 `push` 键）。

注意 iOS 只有在「已添加到主屏幕」后才允许订阅；未安装时按钮会提示先安装。
