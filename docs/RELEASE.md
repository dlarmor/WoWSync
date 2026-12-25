# WoWSync 生产交付、跨平台安装与运维指南

## 1. 跨平台构建与安装包

```bash
make APP_VERSION=v1.0.0 package
```

将在 `dist/` 生成：
- `wowsync-v1.0.0-darwin-amd64.tar.gz`（macOS）
- `wowsync-v1.0.0-linux-amd64.tar.gz`（Linux）
- `wowsync-v1.0.0-windows-amd64.zip`（Windows）
- `SHA256SUMS`（安装包校验清单）

## 2. 代码签名说明

- **macOS**：使用 Developer ID Application 证书签名并公证：
  ```bash
  codesign --deep --force --options runtime --sign "Developer ID Application: <Org>" bin/darwin-amd64/wowsync*
  xcrun notarytool submit dist/wowsync-v1.0.0-darwin-amd64.tar.gz --wait
  ```
- **Windows**：使用 Authenticode 签名：
  ```powershell
  signtool sign /fd SHA256 /tr http://timestamp.digicert.com /td SHA256 bin\windows-amd64\wowsync*.exe
  ```
- **Linux**：对发布包与 `SHA256SUMS` 进行 GPG 分离签名：
  ```bash
  gpg --armor --detach-sign dist/SHA256SUMS
  ```

## 3. 自动更新校验

发布清单 `manifest.json` 格式：
```json
{
  "version": "v1.0.0",
  "url": "https://github.com/dlarmor/WoWSync/releases/tag/v1.0.0",
  "sha256": {
    "darwin-amd64": "...",
    "linux-amd64": "...",
    "windows-amd64": "..."
  }
}
```
客户端执行 `wowsync update-check --manifest <url-or-path>` 校验版本与平台 SHA256。

## 4. 正式 WoW 路径验证与日志诊断

```bash
# 验证正式 WoW _retail_ 目录结构与扫描计数
wowsync verify-wow --root "/Applications/World of Warcraft/_retail_"

# 一键诊断本机配置、服务端连通性、延迟、离线队列与审计日志
wowsync doctor
```

## 5. 监控与告警

服务端暴露 Prometheus 指标端点 `GET /metrics` 与健康探针 `GET /healthz`：
- `wowsync_requests_total`
- `wowsync_errors_total`
- `wowsync_spaces_total`
- `wowsync_versions_total`

建议告警规则：
- `rate(wowsync_errors_total[5m]) > 0`：5xx 服务端异常告警
- `up{job="wowsync"} == 0`：服务不可达告警
