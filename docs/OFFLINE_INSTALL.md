# 离线安装

适用于内网、无外网出口的服务器。

## 1. 在有网机器上准备产物

```bash
# 镜像
docker pull postgres:16.3-alpine redis:7.2-alpine minio/minio:RELEASE.2024-06-13T22-53-53Z
docker pull openforum/api:1.0.0 openforum/ai:1.0.0
docker save -o openforum-images.tar \
  postgres:16.3-alpine redis:7.2-alpine minio/minio:RELEASE.2024-06-13T22-53-53Z \
  openforum/api:1.0.0 openforum/ai:1.0.0

# 代码与前端
tar czf openforum-src.tar.gz --exclude=node_modules --exclude=.git openforum/
```

## 2. 传到目标机

```bash
scp openforum-images.tar openforum-src.tar.gz user@10.0.0.10:/opt/
```

## 3. 导入并安装

```bash
cd /opt && tar xzf openforum-src.tar.gz && docker load -i openforum-images.tar
cd openforum && bash installer/install.sh --offline --skip-docker-check
```

`--offline` 会跳过所有外网拉取，只用本地镜像；前端 `dist` 已在发布包里，
不需要 `npm install`。

## 4. 无镜像仓库时的注意

- `deploy/compose/*.yml` 中的镜像名需与 `docker load` 后的 tag 一致。
- 升级时重复上述「拉取 → save → 传输 → load → upgrade.sh」流程。
- Python 依赖已固化在 AI 镜像中；不要在生产机执行 `pip install`。
