# 视频

## 上传

三段式，支持断点续传（大文件不经过 Web 进程内存）：

```
POST /api/v1/videos/upload                     → { upload_id, part_size, parts }
PUT  /api/v1/videos/upload/:upload_id/parts    (part_number, bytes)
POST /api/v1/videos/upload/:upload_id/complete → 触发转码
```

限制：默认 2 GB（`video.max_size`），分片 8 MB。MIME 与容器格式在完成时校验，
伪装扩展名会被拒绝。

## 转码

完成后进入 worker 池（`video.workers`，默认 CPU 核数一半）：

```
源文件 → ffmpeg 多码率 (360p/720p/1080p) → HLS 切片 (6s) → 写 video_assets
```

- 输出目录 `video.hls_dir`，由 Go 以 `/hls/:id/*file` 提供，禁止目录穿越。
- 转码失败保留源文件并记录原因，管理员可在后台重试。
- 队列在数据库中持久化，进程重启不会丢任务。

## 播放

`GET /api/v1/videos/:id` 返回 `play_url` 与 `qualities`；前端用 video.js + hls.js，
Safari 走原生 HLS。播放鉴权：私有视频返回带签名的临时 URL（默认 2 小时）。

## 存储

`OF_STORAGE_DRIVER=s3` 时切片写入 MinIO/S3，`/hls` 反代到对象存储；
本地模式直接读磁盘，需保证 `video.hls_dir` 有足够空间。

## 配额

会员套餐含 `video_quota`（每月上传数）与 `storage_quota`（GB），超限返回
`40301` 并提示升级。
