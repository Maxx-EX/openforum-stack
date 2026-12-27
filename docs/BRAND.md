# 品牌资产（Brand）

口号：**开放 · 协作 · 共享**（EN: Open · Collaborate · Share）。默认写入 `site.tagline`，
首页 hero、404、注册页与 README 都引用它。

## 标志

网络节点环：五个节点沿环分布，节点之间连成环内的五边形，环外有断口，颜色为浅蓝
（#7FC4EE 一档），在深色液态玻璃 UI 上直接可用。标志的透明版本：
`frontend/public/icons/logo-mark.png`（512×512，白底已抠除）。

## 图标与尺寸

| 文件 | 尺寸 | 用途 |
| --- | --- | --- |
| `public/favicon.ico` | 16/24/32/48 | 浏览器标签、书签 |
| `public/icons/favicon-32.png` | 32 | 高分屏标签页 |
| `public/icons/icon-192.png` | 192 | PWA 普通图标 |
| `public/icons/icon-512.png` | 512 | PWA 启动图、商店 |
| `public/icons/maskable-512.png` | 512 | Android 自适应图标（圆形裁剪安全） |
| `public/icons/apple-touch-icon.png` | 180 | iOS 主屏 |
| `public/icons/logo-mark.png` | 512 | 站内 logo（顶栏 30px、hero 122px） |

图标为深色圆角底（#0B0F14，圆角 22%）+ 居中标志；maskable 版本标志只占 46%，保证
被裁成圆形时不切掉节点。`manifest.webmanifest` 由 `GET /manifest.webmanifest` 动态生成，
`purpose` 已按 `any` / `maskable` 分开声明。

## 换标流程

1. 准备 1024×1024 白底标志图；
2. 按上表尺寸生成（深底圆角 + 居中，透明版直接抠白）；
3. 替换 `frontend/public/icons/*`，同步 `app/` 顶栏与 `index.html` 的 `<link rel="icon">`；
4. `frontend` 重新 `vite build`，`GET /manifest.webmanifest` 校验 icons 列表。
