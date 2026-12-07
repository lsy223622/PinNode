[English](README.md) | 简体中文

<p align="center">
  <img src="assets/pinnode-nine-ring.svg" alt="PinNode" width="128">
</p>

<h1 align="center">PinNode</h1>

<p align="center">
  用 6 位一次性配对码，把任意 Android 手机变成即用即走的 Tailscale 受管节点 —— 哪怕现场 Wi-Fi 断了外网。
</p>

<p align="center">
  <a href="https://github.com/lsy223622/PinNode/releases/latest">
    <img src="https://img.shields.io/github/v/release/lsy223622/PinNode?style=flat-square" alt="Latest Release">
  </a>
  <a href="https://github.com/lsy223622/PinNode/actions/workflows/server.yml">
    <img src="https://github.com/lsy223622/PinNode/actions/workflows/server.yml/badge.svg" alt="Server CI">
  </a>
  <a href="https://github.com/lsy223622/PinNode/actions/workflows/android.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/lsy223622/PinNode/android.yml?style=flat-square&label=Android%20CI" alt="Android CI">
  </a>
  <img src="https://img.shields.io/badge/Go-1.27.3-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27.3">
  <img src="https://img.shields.io/badge/Android-13%2B%20(API%2033%2B)-3DDC84?style=flat-square&logo=android&logoColor=white" alt="Android 13+">
  <a href="LICENSE">
    <img src="https://img.shields.io/badge/License-GPL--3.0-blue?style=flat-square" alt="License: GPL-3.0">
  </a>
</p>

<p align="center">
  <a href="#快速开始">快速开始</a> ·
  <a href="#内置模板">内置模板</a> ·
  <a href="#工作原理">工作原理</a> ·
  <a href="#文档导航">文档导航</a>
</p>

<p align="center">
  <img src="docs/screenshots/android-pairing.png" alt="PinNode Android 六位 PIN 配对界面" width="260">&nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/screenshots/android-connected.png" alt="PinNode Android 已连接救援节点状态页" width="260">
</p>
<p align="center">
  <sub>Android 客户端：6 位 PIN 一次性配对 &nbsp;·&nbsp; 双网络救援节点状态（Tailscale 走移动数据，LAN 走 Wi-Fi）</sub>
</p>

<p align="center">
  <img src="docs/screenshots/server-console.png" alt="PinNode 服务端 Console 管理控制台" width="720">
</p>
<p align="center">
  <sub>PinNode 服务端控制台：待兑换授权码、活动节点健康快照与实时路由状态</sub>
</p>

---

## 为什么做 PinNode？

现场排查一台断了外网的路由器、NAS 或隔离内网时，你往往不想把自己的 Tailscale 账号登录到别人的手机上，也不想事后满世界手动删设备、撤路由。

PinNode 把这件事拆得很干净：**PinNode Server** 保管 Tailscale OAuth 凭据并掌控节点策略，**PinNode Android** 只需要输入管理员给的 **6 位一次性 PIN** 就能入网、干活、退出后自动清理。

- **手机端零长期凭据** —— OAuth/API 密钥全程加密留在服务端，手机只拿一次性的短期 auth key 和会话令牌。
- **无外网 Wi-Fi 双网救援** —— 现场 Wi-Fi 没外网时，Tailscale 控制面、WireGuard/DERP 和非 LAN 流量固定走**移动数据**，只有授权的 LAN 网段走 **Wi-Fi**（找不到指定网卡直接 fail-closed，绝不静默串网）。
- **与官方 Tailscale 共存** —— 独立包名（`com.lsy223622.pinnode`）和独立数据目录，不影响手机上已装的官方 Tailscale 客户端。
- **全程可控、自动回收** —— 支持管理员后台热更新配置（乐观锁 `PATCH`）、实时 Console 与 SSE 日志流，会话结束自动撤销路由并删除节点。

## 内置模板

所有模板底层都跑同一套会话状态机，后台提供四种开箱预设：

| 模板 | 流量走向 | 适用场景 |
| --- | --- | --- |
| **救援连接 (Rescue)** | 控制面/非 LAN → 蜂窝 · LAN → Wi-Fi | 现场 Wi-Fi 无外网时，默认把当前 Wi-Fi 网关作为 `/32` 路由发布出去。 |
| **Wi-Fi 子网路由** | 跟随系统默认选网 | 自动发布当前所连 Wi-Fi 的规范 IPv4 子网（或自定义 CIDR）。 |
| **Exit Node** | 跟随系统默认选网 | 作为出口节点发布 `0.0.0.0/0` 与 `::/0`，或让手机使用远端 Exit Node。 |
| **普通节点** | 跟随系统默认选网 | 作为标准受管节点加入 tailnet（接受下发路由与 DNS，不发布本地 LAN）。 |

## 工作原理

```mermaid
flowchart LR
    Admin["管理员浏览器"] -->|"1. 配置策略并生成 6 位 PIN"| Server["PinNode Server (Go + SQLite)"]
    Server <-->|"OAuth / API (服务端加密保存)"| TS["Tailscale API"]
    Phone["PinNode Android"] -->|"2. 兑换 PIN (幂等)"| Server
    Server -->|"3. 下发一次性 auth key + 配置"| Phone
    Phone -->|"4. 以随机主机名加入 tailnet"| TS
    Phone -->|"5. 绑定精确 Node ID 并持续同步"| Server
```

1. **生成 PIN**：管理员在后台选好 Tailscale 凭据、配好模板或自定义参数，生成 6 位 PIN（默认 5 分钟过期，单次有效）。
2. **兑换入网**：手机端输入服务器地址和 PIN。服务端验证后签发一个不可复用、预授权、非临时的 auth key（正式版带 `tag:pinnode`，Debug 版带 `tag:pinnode-test`）。
3. **绑定精确 Node ID**：手机用随机生成的 provisioning hostname 入网后，服务端核对设备创建时间、tag 和非临时属性，把唯一的 `nodeId` 写入 SQLite，按需设置静态 Tailscale IPv4 并启用精确路由。
4. **同步与回收**：运行期间手机按周期同步配置版本（`revision`）。触发到期时间、断网、关闭 App（`onAppClose`）或管理员点击**停止**后，服务端先清空设备路由、再删除 Tailscale 节点并撤销残留 auth key。

## 快速开始

### 1. 启动 PinNode Server

从 [GitHub Releases](https://github.com/lsy223622/PinNode/releases) 下载 `linux-amd64` 压缩包，或用 Go `1.27.3` 从源码编译：

```bash
git clone https://github.com/lsy223622/PinNode.git
cd PinNode
cd server && go build -o ../pinnode-server . && cd ..
```

准备持久化目录和环境变量（服务端直接读取进程环境变量，**不会**自己解析 `.env` 文件）：

```bash
sudo install -d -m 700 -o pinnode -g pinnode /var/lib/pinnode
cp server/.env.example pinnode.env
$EDITOR pinnode.env
```

至少配置以下几项：

```bash
PINNODE_LISTEN_ADDR=127.0.0.1:6633
PINNODE_TAILNET=your-tailnet.example
PINNODE_DATABASE_PATH=/var/lib/pinnode/pinnode.db
PINNODE_SECRET_PATH=/var/lib/pinnode/pinnode.secret
PINNODE_ALLOW_REMOTE_SETUP=false
```

导入环境并启动，检查 `/healthz`：

```bash
set -a && . ./pinnode.env && set +a
./pinnode-server

curl http://127.0.0.1:6633/healthz
# {"status":"ok"}
```

> [!IMPORTANT]
> 首次启动会在数据库旁生成 32 字节实例根密钥 `pinnode.secret`。**备份时必须把 `pinnode.db`（用 `pinnode-server backup` 生成一致性快照）和 `pinnode.secret` 成对分开保管**；一旦该文件存在，环境变量无法覆盖它。

### 2. 初始化管理员与 Tailscale 凭据

首次创建管理员账号默认只允许本机（`loopback`）访问。远程部署时用 SSH 端口转发：

```bash
ssh -L 6633:127.0.0.1:6633 user@your-server
```

浏览器打开 `http://127.0.0.1:6633/`，设置管理员密码（至少 15 位），然后添加 **Tailscale OAuth Client**（推荐，比 90 天 API Token 更安全可控）：

- **所需 Scope**：`auth_keys`、`devices:core`、`devices:routes`
- **Tag 对齐**：允许该 OAuth Client 分配 `tag:pinnode`（正式包）或 `tag:pinnode-test`（Debug 包），并在 tailnet ACL 中配置对应的 `tagOwners` / `autoApprovers`。

> [!TIP]
> 远程使用务必在服务端前加 HTTPS 反向代理（Nginx / Caddy / Traefik），并把 `PINNODE_TRUSTED_PROXY_CIDRS` 设成反代来源网段。现成模板见 [`deploy/nginx.conf`](deploy/nginx.conf) 和 [`deploy/pinnode.service`](deploy/pinnode.service)。

### 3. 手机端配对

1. 从 [GitHub Releases](https://github.com/lsy223622/PinNode/releases) 安装签名 APK（要求 Android 13+ / API 33+）。
2. 填入 PinNode Server 的 HTTPS 地址（固定服务器定制包会自动隐藏此输入框）。
3. 授予 Android VPN 权限。
4. 输入管理员给出的 6 位 PIN，等待自动入网。

## 配置与参数参考

<details>
<summary><strong>服务端环境变量一览</strong></summary>

| 变量 | 默认值 / 示例 | 说明 |
| --- | --- | --- |
| `PINNODE_LISTEN_ADDR` | `:6633`（正式） / `:6634`（Debug） | HTTP 监听地址；接反代时建议 `127.0.0.1:6633`。 |
| `PINNODE_TAILNET` | `-`（模板：`example.com`） | 目标 tailnet 名称，生产环境必须显式指定。 |
| `PINNODE_TAILSCALE_BASE_URL` | `https://api.tailscale.com` | 仅本地测试/Mock 时覆盖。 |
| `PINNODE_DATABASE_PATH` | `data/pinnode.db` | SQLite 路径（WAL 模式）。 |
| `PINNODE_SECRET_PATH` | `<db目录>/pinnode.secret` | 实例根密钥路径（仅在数据库旁尚无密钥文件时生效）。 |
| `PINNODE_INSTANCE_KEY` | 未设置 | Base64 编码的 32 字节根密钥（仅首次全新部署无密钥文件时生效）。 |
| `PINNODE_CODE_TTL` | `5m` | 6 位配对码有效期。 |
| `PINNODE_PROVISIONING_TTL` | `10m` | 节点供应与 auth key 窗口（最小 `1m`）。 |
| `PINNODE_SYNC_LEASE_TTL` | `5m` | `onAppClose` 会话的清理租约有效期（最小 `2m`）。 |
| `PINNODE_ADMIN_SESSION_TTL` | `12h` | 管理员登录有效期（`15m`–`7d`）。 |
| `PINNODE_POW_DIFFICULTY` | `18` | 登录/注册 PoW 难度（`16`–`24`）。 |
| `PINNODE_ALLOW_REMOTE_SETUP` | `false` | 是否允许非本机发起首次管理员注册。 |
| `PINNODE_TRUSTED_PROXY_CIDRS` | 空 | 允许透传 `X-Forwarded-*` 的可信反代网段。 |

</details>

<details>
<summary><strong>Session 配置字段说明</strong></summary>

| 字段 | 行为说明 |
| --- | --- |
| `networkMode` | `default`（优先非计费系统网络）或 `cellular`（控制面/非 LAN 走蜂窝，`wifiRoutes` 走 Wi-Fi）。 |
| `acceptRoutes` / `acceptDNS` | 对应 Tailscale `RouteAll` / `CorpDNS`。 |
| `tailscaleIp` | 绑定节点后由服务端指定 Tailscale IPv4（`100.64.0.0/10`）。 |
| `useExitNode` | 让手机走指定 Exit Node（支持 ID、IP 或 `auto:any`）。 |
| `subnetRouter` + `advertiseRoutes` | 广告并由服务端启用最多 16 条规范 CIDR。 |
| `autoGatewayRoute` | 自动把当前 Wi-Fi IPv4 网关加入为 `/32`（与 `autoWiFiSubnetRoute` 互斥）。 |
| `autoWiFiSubnetRoute` | 自动加入当前 Wi-Fi 接口所在的规范 IPv4 子网。 |
| `advertiseExitNode` | 广告 `0.0.0.0/0` 与 `::/0`（不会进入 `wifiRoutes`）。 |
| `exitPolicy` | 支持配置时长（`afterConfigSeconds` / `afterLoginSeconds`）、定点时间（`at`）、断网退出（`any-change` / `wifi-lost` / `cellular-lost`）和 `onAppClose`。 |

</details>

## 从源码构建

```bash
# 服务端测试与静态检查
cd server && go test ./... && go vet ./...

# 仓库 Go 测试（跳过需 Android NDK 的 libtailscale）
make go-test

# Android 单元测试与 Debug APK（输出 ./pinnode-debug.apk）
make pinnode-debug
```

- **Android 构建工具链**：Min API `33`（Android 13）、Compile/Target API `36`、NDK `30.0.16248370`、Java/Kotlin `17`、AGP `8.13.0`、Kotlin `1.9.22`。可执行 `make androidsdk` 安装所需 SDK 组件。
- **固定服务器定制包**：复制 `android/local.properties.example` 为 `android/local.properties`，填入 `pinnode.serverUrl`、`pinnode.serverName` 和 `pinnode.serverLocked=true`。定制包会自动追加 `.custom` 包名后缀（Debug 再加 `.debug`）。

## 当前验证边界

- **双网 `cellular` 模式**：已在 Android 16 参考设备上做过实机验证；不同厂商 ROM、基带和 IPv6 环境上线前仍建议实机测试。
- **厂商强杀（OEM Force-Kill）**：强杀可能跳过 Android 生命周期回调；VPN 会随进程立即退出，远端节点清理会在下次打开 App 或服务端 `onAppClose` 租约到期后完成。
- **手机重启恢复**：普通进程重建的会话恢复已实现，但物理重启后的行为尚未单独做实机验收。
- **Tailscale API 异常**：即便本地 VPN 已停，上游 API 短暂故障也会延迟路由撤销或删机，由服务端 reaper 周期重试兜底。
- **高级 Tailscale 偏好**：`runSSHServer`、`runWebClient`、`appConnector`、`remoteConfig` 等字段已映射到后端 prefs，但未在真实 tailnet 上逐项完整实测。

## 文档导航

| 文档 | 内容 |
| --- | --- |
| [服务端运维手册 (`server/README.md`)](server/README.md) | systemd + Nginx 生产部署、OAuth 配置、在线备份恢复、凭据轮换与密码重置 |
| [系统架构 (`docs/architecture.md`)](docs/architecture.md) | 组件关系、状态机、双网络 socket 绑定与生命周期恢复 |
| [HTTP API v1 (`docs/api.md`)](docs/api.md) | 接口说明、能力协商与稳定错误码 |
| [OpenAPI 3.1 (`docs/openapi.yaml`)](docs/openapi.yaml) | 机器可读接口契约 |
| [威胁模型 (`docs/threat-model.md`)](docs/threat-model.md) | 资产、信任边界、密码学控制与残余风险 |
| [发布指南 (`docs/releasing.md`)](docs/releasing.md) | 版本号规则、APK 签名、产物命名与发布前验收矩阵 |
| [上游改动记录 (`docs/upstream-changes.md`)](docs/upstream-changes.md) | 基于 Tailscale `v1.102.4` 的最小 `netstack.go` 与 JNI 补丁说明 |

## 安全与协议

- **漏洞报告**：请通过 [GitHub Security Advisories](https://github.com/lsy223622/PinNode/security/advisories/new) 私有通道提交（详见 [`SECURITY.md`](SECURITY.md)），切勿在公开 Issue 中附带凭据、令牌或数据库备份。
- **开源协议**：PinNode 本体采用 [GNU General Public License v3.0](LICENSE)。所含 Tailscale 及第三方代码声明保留在 [`LICENSES.md`](LICENSES.md)、[`NOTICE`](NOTICE) 与 [`PATENTS`](PATENTS) 中。
