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

首次使用需手动安装包含更新器的发行包。桌面客户端每次启动时后台检查 GitHub 最新稳定版，自动安装后需退出进程再启动。页面顶部显示状态。用 `wowsync-gui --auto-update=false` 关闭。开发版默认不检查。

命令行执行 `wowsync update-check` 查看可用版本，执行 `wowsync self-update` 安装。加 `--dry-run` 可仅检查。两个客户端分别更新自身，服务端独立部署。旧版自定义清单仍通过 `--manifest` 指定。

使用形如 `v1.2.3` 的稳定版标签。Release 在打包后执行 `python3 scripts/updates.py "$GITHUB_REF_NAME"`，将八个独立程序和 `updates.json` 上传到同一 Release。清单包含 version 和以文件名为键的 sha256 映射。客户端需要能匿名访问 GitHub Releases，并对程序所在目录有写权限。仅安装更高版本。校验依赖同一发布源，尚无独立签名。Windows 保留上一版为 .previous。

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
