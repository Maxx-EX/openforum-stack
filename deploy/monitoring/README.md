# 监控

- `prometheus.yml`：抓取 API `/metrics`（如开启）与容器指标。
- `grafana/dashboard.json`：请求量、P95 延迟、错误率、WS 连接数、转码队列深度。
- 告警建议：5xx 比例 > 1%、健康检查连续 3 次失败、磁盘 > 85%、转码失败率 > 5%。

没有 Prometheus 时，`GET /api/v1/admin/system/stats` 与 `/healthz` 足以做基础探活。
