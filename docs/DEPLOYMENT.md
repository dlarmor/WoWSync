# WoWSync 生产部署与持久化指南

## 1. 持久化后端选型

- `json`（默认兼容模式）：`wowsync-server --backend json --data wowsync-data.json`
  适合单机轻量部署，保持与历史版本完全兼容。
- `db`（生产级 WAL + 内容寻址 Blob 存储）：`wowsync-server --backend db --data /var/lib/wowsync/db`
  每次写入先落盘 `wal.log` 并 `fsync`，再原子更新 `snapshot.json` 并将文件内容去重存储在 `blobs/<sha256>`，保证重启与并发下的持久性。
- 外部 SQL（PostgreSQL / SQLite）：`syncserver.SQLSchemaMigrations()` 与 `syncserver.MigrateDB(*sql.DB)` 提供 v1~v3 幂等建表与迁移脚本（`users`、`spaces`、`space_members`、`devices`、`tokens`、`invites`、`versions`、`version_files`、`blobs`）。

## 2. 从 JSON 迁移到 DB 模式

```bash
wowsync-server migrate --from-json /var/lib/wowsync/wowsync-data.json --to-db /var/lib/wowsync/db
```

## 3. 备份与恢复

```bash
# 备份
wowsync-server backup --data /var/lib/wowsync/db --out /backups/wowsync-$(date +%F).tar.gz

# 恢复
wowsync-server restore --in /backups/wowsync-2026-12-25.tar.gz --data /var/lib/wowsync/db-restored
```

## 4. 多实例部署建议

1. 在前置反向代理（Nginx / Caddy / ALB）终止 TLS 或使用 `--tls-cert` / `--tls-key` 开启直连 HTTPS。
2. 多实例无状态部署时，将所有实例指向共享 PostgreSQL（通过 `MigrateDB` 初始化表结构）与共享对象存储（S3/OSS 存储 `blobs`）。
3. 健康检查探针指向 `GET /healthz`（返回 `200 ok`）。
4. 建议设置强随机 `--token` 作为管理员 API Key，日常客户端通过 `/v1/auth/register` 与 `/v1/auth/login` 获取可撤销的 Bearer 访问令牌与刷新令牌。
# Docker

Sync commits may be up to 64 MiB. If a reverse proxy is used, configure its request limit at least as high, for example Nginx with `client_max_body_size 64m;`. A `413 Request Entity Too Large` response from the proxy occurs before WoWSync can process the request.

The release workflow publishes the server image to GHCR when a `v*` tag is pushed.

```bash
docker login ghcr.io
docker pull ghcr.io/<owner>/wowsync-server:v0.0.1
docker volume create wowsync-data
docker run -d --name wowsync-server -p 8787:8787 \
  -v wowsync-data:/var/lib/wowsync \
  ghcr.io/<owner>/wowsync-server:v0.0.1 --token 'change-me'
```

For production, put TLS in a reverse proxy and use a strong secret. The `db` backend stores its WAL, snapshot, and blobs under `/var/lib/wowsync/db`, so that path must be persistent and backed up.
