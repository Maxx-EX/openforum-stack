# 管理后台救急入口（服务器密钥）

管理员忘记密码、SMTP 又发不出去时，不需要进数据库改哈希，用**服务器密钥**登录即可。

## 它是什么

安装时服务器生成一把 20 位密钥，形如 `K7M2P-9XQ4R-T3VW8-Z6N5B`：

- 只在**生成时显示一次**（安装向导完成页），数据库里只存 bcrypt 哈希，任何接口都读不回明文；
- 字符集去掉了 `0/O`、`1/l/I`，方便照着屏幕手输；
- 登录时把它填进**密码框**，用户名填密钥绑定的管理员账号（默认 `admin`）；
- 管理员若开了两步验证，仍然要过 TOTP，密钥不能绕过二次验证；
- 密码照常可用，两者并存，互不影响。

## 在哪里拿到 / 换掉

| 入口 | 操作 |
| --- | --- |
| 安装向导完成页 | 首次安装自动生成并显示一次，务必当场保存 |
| 管理后台 → 站点设置 → 「管理后台密钥」 | 查看是否已设置、绑定谁、生成时间；「重新生成」立刻作废旧密钥；「清除」彻底停用 |
| 命令行 | `openforum admin-key`（查看）、`--rotate --user admin`（重新生成并打印）、`--clear`（清除） |
| 接口 | `GET /admin/admin-key`、`POST /admin/admin-key`、`DELETE /admin/admin-key`（均需 `admin.settings` 权限） |

## 换服务器 / 换社区名会不会失效

不会。密钥存在数据库 settings 表（`admin.key_hash` / `admin.key_username` / `admin.key_created_at`），跟站点名、域名无关；改 `site.name` 只影响展示与发信里的 `{{site}}`。

## 排错

- 登录提示 `invalid credentials`：确认用户名是管理员账号本身，不是邮箱别名；确认密钥没被「重新生成」覆盖。
- 想彻底重置：`openforum admin-key --clear`，再用 `openforum reset-password --user admin --password ...` 设新密码。
