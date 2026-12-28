# OpenForum 1.1.0

自托管开源社区：Go 后端 + Python AI + Vue3/PWA。中文 / English 双语界面。

## 包里有什么

```
bin/openforum-server   常驻服务（HTTP API + 静态站点）
bin/openforum          CLI（install / migrate / backup / restore / status / editions）
web/                   预构建前端（含 PWA 图标与 manifest）
installer/             一键安装、升级、备份、回滚脚本（sh / ps1）
deploy/                compose、nginx、postgres、监控、开发脚本
docs/                  安装、部署、升级、API、安全、i18n、OAuth 等文档
```

## 最快跑起来（SQLite，单机试跑）

```bash
chmod +x bin/openforum-server
OF_DB_DRIVER=sqlite OF_APP_DATA_DIR=./data OF_APP_ENV=dev \
OF_HTTP_ADDR=:8080 OF_HTTP_STATIC_DIR=./web \
./bin/openforum-server
```

打开 http://localhost:8080/install 走安装向导。

## 生产部署

见 `docs/INSTALL.md` 与 `installer/install.sh`；Docker 走 `deploy/compose`。
上线前务必设置 `OF_SECURITY_SECRET`（32 字节以上随机值）并把 `OF_APP_ENV=production`。

## 1.1.0 变更

- 第三方网页授权：GitHub / Google / Gitee / 自定义 OAuth，后台配置即时生效。
- 中英双语界面：顶栏一键切换，按设备记忆；验证码邮件双语。
- 邮箱授权码前置校验：注册邮箱验证码开启前必须有可用发信配置。
- 审核台支持按违禁词命中筛选；首页侧栏显示关注的标签。
