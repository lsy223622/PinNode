# PinNode 发布指南

每次正式 Release 会同时产出 **签名 Android APK**、**Linux `amd64` 服务端压缩包**、对应 **SHA-256 校验文件** 与合并许可证。所有发布产物均不包含数据库、`pinnode.secret`、环境变量文件或任何凭据。

---

## 1. 版本号与 `versionCode` 规则

应用版本统一维护在根目录 [`version.properties`](../version.properties)。Android `versionCode` 由 `major.minor.patch` 确定性计算：

```text
300,000,000 + major * 1,000,000 + minor * 10,000 + patch * 10 + platform
```

- `300,000,000` 为历史迁移基数，确保新发布包可原地覆盖既有正式签名包。
- `platform`：手机/平板为 `0`，Android TV 为 `1`（例如 `0.3.1` 手机端为 `300030010`）。
- 约束：`minor` 范围 `0–99`，`patch` 范围 `0–999`，已公开的版本号**不得复用或降级**。

### 安装包变体与包名后缀
- 基础包名：`com.lsy223622.pinnode`
- 自定义服务器构建：追加 `.custom`
- Debug 构建：追加 `.debug`（两者叠加为 `com.lsy223622.pinnode.custom.debug`）

---

## 2. 签名密钥与 GitHub Secrets

Android 覆盖升级必须保持同一把签名私钥。正式构建前请确保 keystore、密码、alias 与证书 SHA-256 指纹至少有两份离线备份，**严禁将 keystore、密码或 Base64 文本提交到仓库**。

默认工作流使用 alias `pinnode`（如现有 keystore alias 不同，请改工作流中的 `JKS_ALIAS`）。在 GitHub 仓库 **Settings → Environments → `release`** 中配置以下 Secrets：

- `PINNODE_KEYSTORE_BASE64`
- `PINNODE_KEYSTORE_PASSWORD`
- `PINNODE_KEY_PASSWORD`

推荐使用 GitHub CLI 直接从安全目录写入，避免在磁盘留下 Base64 临时文件：

```powershell
$repo = 'lsy223622/PinNode'
$keystorePath = Resolve-Path '.\pinnode-release.jks'
$keystoreBase64 = [Convert]::ToBase64String([IO.File]::ReadAllBytes($keystorePath))
$keystoreBase64 | gh secret set PINNODE_KEYSTORE_BASE64 --env release --repo $repo
Remove-Variable keystoreBase64

gh secret set PINNODE_KEYSTORE_PASSWORD --env release --repo $repo
gh secret set PINNODE_KEY_PASSWORD --env release --repo $repo
```

### 公开构建 vs 私有定制构建
- 规范仓库 `lsy223622/PinNode` 的 release 工作流会无条件忽略 `PINNODE_SERVER_URL`、`PINNODE_SERVER_NAME` 与 `PINNODE_SERVER_LOCKED`，确保公开 APK 为可编辑服务器版本。
- 私有 fork 如需发布固定服务器版本，可在自己的 `release` environment 中配置上述三个变量（`PINNODE_SERVER_LOCKED=true` 时要求 URL 与名称同时存在）。

---

## 3. 发布资产与许可证布局

工作流从 `version.properties` 读取版本号，并附加实际构建提交的 7 位短哈希 `<commit>`：

```text
pinnode-android-v<version>-<commit>.apk
pinnode-android-v<version>-<commit>.apk.sha256
pinnode-server-v<version>-linux-amd64-<commit>.tar.gz
pinnode-server-v<version>-linux-amd64-<commit>.tar.gz.sha256
pinnode-v<version>-<commit>-LICENSES.md
```

- 服务端压缩包内固定只包含 `pinnode-server` 与 `LICENSES.md`；APK 内 `assets/LICENSES.md` 与 Release 附件同源。
- `scripts/build_license_bundle.py` 会汇总根许可证、第三方声明与锁定版本的 Tailscale 依赖清单，CI 构建前会自动执行 `--check` 校验一致性。
- 校验文件仅记录 basename，下载到同一目录后可直接运行 `sha256sum -c <asset>.sha256`。

---

## 4. 发布操作流程

1. 更新 `version.properties`（并同步中英文 README 中的版本信息），跑完测试并确认工作区干净。
2. （可选预演）在 GitHub Actions 手动触发 `Release APK` 工作流，输入 `v<version>` 验证签名 Secrets、四 ABI 构建与服务端产物（仅产出临时 artifact，不发 Release）。
3. 执行 `make tag_release` 将 `v<version>` tag 推送到 GitHub，并基于该 tag 创建 GitHub Release 触发正式构建。
4. 验收产物：核对 `apksigner verify --verbose --print-certs` 证书指纹、四 ABI、16 KB 对齐、SHA-256 校验和及内嵌 `assets/LICENSES.md`。
5. 服务端升级时从 Release 下载并校验 `.tar.gz`，备份旧二进制与一致性数据库快照后再替换重启（详见 [`server/README.md`](../server/README.md)）。

---

## 发布前验收矩阵

打正式 tag 前建议按以下维度保留实测记录（“构建成功”或“mock 单测通过”不可替代真实链路验收）：

| 维度 | 验收要点 |
| --- | --- |
| **服务端** | 使用 `server/go.mod` 要求版本跑通 `go test -race ./...`、`go vet ./...` 与 `govulncheck`；Debug `:6634` 与真实 HTTPS 反代联调检查 `/healthz`、登录、静态缓存头及 SSE（可信代理仅配精确 CIDR）。 |
| **管理控制台** | PIN 创建/自然过期/兑换；Console 的 pending/active 流转、6 种健康态、活动会话超历史查询上限、节点离线降级；Logs 多维筛选、暂停/继续、断线 `reset` 重载及会话失效收回。 |
| **Android & 原生层** | `testDebugUnitTest`、`testReleaseUnitTest` 与 `./tool/go test -race tailscale.com/wgengine/netstack`；`arm64` 目标漏洞扫描；专用 AVD 或真机完成配对、同步、日志补传、正常停止、超时清理与清理失败重试。 |
| **升级与恢复** | 使用 `pinnode-server backup` 创建一致性快照，在隔离目录配套 `pinnode.secret` 恢复并验证管理员登录、旧会话清理及同 ID 凭据轮换。 |
| **正式发布包** | 清空应用数据后安装签名 Release APK，核对包名、版本号、证书指纹、可编辑服务器变体及 `assets/LICENSES.md`，并通过 `sha256sum -c` 核对全部附件。 |
