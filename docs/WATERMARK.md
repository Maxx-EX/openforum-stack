# 图片水印（Image Watermark）

作者上传图片时可以决定是否在图片右下角烙上署名。三种模式，作者自己选：

| 模式 | 值 | 效果 |
| --- | --- | --- |
| 不打水印 | `off` | 原图字节不变 |
| 打作者名 | `name`（默认） | 半透明深色底板上写 `© 昵称` |
| 打作者专属 ID | `id` | 写 `OF-XXXXXXXX` 站点码，改昵称也不变 |

## 为什么默认打名字

社区图片被转发、被截图、被二次搬运是常态。水印直接烧进像素（不是前端叠一层 CSS），
所以浏览器另存、右键复制、第三方抓取都带得走；同时也告诉看的人"这张图有主"。
头像和主页背景图默认传 `watermark=off`：这两处会被裁切，打上去只剩半截，没有意义。

## 接口

```http
GET  /api/v1/me/preferences
PUT  /api/v1/me/preferences       {"watermark_mode": "off|name|id"}

POST /api/v1/media                multipart: kind, filename, file, watermark?
```

`GET /me/preferences` 返回：

```json
{
  "watermark_mode": "name",
  "watermark_name": "© admin",
  "watermark_id": "OF-E58B9B04",
  "choices": ["off", "name", "id"],
  "supported": true
}
```

- 上传时的 `watermark` 表单字段可临时覆盖偏好（例如头像传 `off`），不写则用账号偏好。
- 返回的 `watermark` 字段记录实际烙了什么，例如 `name:© admin`、`id:OF-E58B9B04`，
  没打则为空；该值也存进 `media_objects.watermark`，便于日后追责与统计。

## 站点码规则

`OF-` + 用户 `public_id`（UUID）去掉连字符后前 8 位大写。稳定、不可猜、和昵称解耦，
同时足够短，能塞进图片角落。

## 渲染细节

- 尺寸：字号约为图片宽度的 1/45，限 15–46 px；底板内边距约字号的 0.55 倍。
- 位置：右下角，距边缘约 0.6 个字号。
- 底板：`rgba(12,14,18,0.59)`，白字 `rgba(255,255,255,0.93)`，在亮图和暗图上都读得清。
- 只处理 JPEG / PNG；GIF、WebP 跳过（重编码会毁动画或换容器）。
- 超过 4000 万像素或小于 64 px 的图跳过，避免解码打爆内存。
- JPEG 质量 92 重新编码；PNG 无损。
- 颜色值统一用 `color.NRGBA`。用 `color.RGBA{255,255,255,236}` 这种 R>A 的
  "预乘"值会让 PNG 编码器反预乘出一圈空心描边（实测字变成镂空轮廓），
  单测 `TestTextIsSolidNotOutline` 专门盯这个回归。

## 字体

按顺序找：`OF_WATERMARK_FONT` → Noto Sans CJK（ttc/otf）→ AR PL UMing → DejaVu Sans →
Lato → PingFang（macOS）→ 微软雅黑（Windows）→ 扫 `/usr/share/fonts` →
最后用内嵌的 `assets/NotoSans-Regular.ttf`（512 KB，OFL 许可，随二进制分发）。

因此最小化容器（CI、scratch 镜像）也一定画得出拉丁字母；只有中文字形依赖系统 CJK 字体。
中文昵称在无 CJK 字体的机器上会自动回落成 `OF-XXXXXXXX`，而不是画一串方块。

字体缺失时 `supported=false`，设置页会提示管理员安装字体或设置 `OF_WATERMARK_FONT`。

## 测试

```bash
cd backend-go
go test ./internal/watermark/ -v          # 渲染、跳过规则、可渲染性、实心字形
go test ./internal/router/ -run Watermark # 偏好读写、上传水印、覆盖参数、落盘字节
```
