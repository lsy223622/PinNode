# PinNode 系统架构

## 1. 总体结构

PinNode 由三部分组成：**管理员浏览器（Web Console）**、**PinNode Server（控制面）** 与 **PinNode Android（受管节点数据面）**。长期 Tailscale OAuth/API 凭据只留在服务端，手机端通过一次性 6 位 PIN 完成入网与授权。

```mermaid
flowchart TB
    Admin["管理员浏览器<br/>Cookie + CSRF + 同源校验"] -->|"配置下发 / Console / SSE 日志"| Server["PinNode Server (Go + SQLite)"]
    Server <-->|"OAuth / API (AES-256-GCM 加密存储)"| TS["Tailscale API<br/>设备校验 / 路由启用 / 删机"]
    Phone["PinNode Android<br/>Tailscale Go + VpnService"] <-->|"1. PIN 兑换 + revisioned sync"| Server
    Phone <-->|"2. WireGuard / DERP / Control"| TS
    Phone -->|"3a. default: 跟随系统选网"| OSNet["OS 默认网络"]
    Phone -->|"3b. cellular: 控制面/非 LAN 走蜂窝, wifiRoutes 走 Wi-Fi"| DualNet["双网络 Socket Binder"]
```

PinNode Android 使用独立包名（`com.lsy223622.pinnode`）和独立数据目录，与官方 Tailscale 客户端完全隔离；它复用 Tailscale Go backend 与 LocalAPI 数据面，同时用服务端受管的单屏 UI 取代本地账号登录与复杂配置页。

---

## 2. 节点供应与生命周期状态机

```mermaid
flowchart LR
    P1["1. 生成 6 位 PIN<br/>(5m 过期, 单次有效)"] --> P2["2. 兑换 PIN (幂等)<br/>校验能力门槛"]
    P2 --> P3["3. 签发一次性 Auth Key<br/>(10m, 非临时, 带受管 Tag)"]
    P3 --> P4["4. 节点入网<br/>(随机 provisioning hostname)"]
    P4 --> P5["5. 绑定精确 Node ID<br/>(唯一约束 + IP/路由启用)"]
    P5 --> P6["6. 运行期 Revisioned Sync<br/>(热更新配置 / 续期租约)"]
    P6 --> P7["7. 退出与清理<br/>(撤路由 → 删设备 → 撤 Key)"]
```

### 核心设计约束
- **先验能力，再发 Key**：创建会话前服务端先将 `SessionConfig` 编译为规范化路由与能力门槛；客户端缺少必要能力时直接拒绝，**不会**消耗 PIN 或向 Tailscale 申请 auth key。
- **精确 Node ID 绑定**：每个会话生成不可预测的 `provisioningHostname`。设备上线后，服务端核对创建时间、主机名、预期 tag 与 `isEphemeral=false`，再以数据库唯一约束绑定 `nodeId`。此后的路由修改、撤销和删机全部围绕精确 `nodeId` 进行，不按主机名或 tag 模糊匹配。
- **幂等重放**：`POST /v1/sessions` 强制要求 `Idempotency-Key`。auth key 创建成功后，服务端在单个 SQLite 事务内同时完成 PIN 消费、会话落库和加密重放响应写入；客户端网络超时重试同一键时直接返回原响应，设备绑定完成后清理重放密文。

---

## 3. 配置映射与路由隔离

`POST /v1/pairing-codes` 与 `PATCH /v1/sessions/{sessionId}/config` 共用同一套规范化与策略编译逻辑：

| 配置项 | Android / Go 端行为 |
| --- | --- |
| `networkMode=default` | 优先使用非计费且具备 Internet/DNS 的网络，其次回退到其他可用网络。 |
| `networkMode=cellular` | Tailscale 控制面、DERP、endpoint 与非 LAN 转发绑定到移动数据；`wifiRoutes` 走 Wi-Fi。 |
| `acceptRoutes` / `acceptDNS` | 映射为 Tailscale `RouteAll` / `CorpDNS`。 |
| `tailscaleIp` | 绑定成功后由服务端调用 Tailscale API 设置节点 IPv4（`100.64.0.0/10`）。 |
| `useExitNode` | 映射为 `ExitNodeID`、`ExitNodeIP` 或 `AutoExitNode`（`auto:any`）。 |
| `subnetRouter` + CIDR | 客户端通过 `AdvertiseRoutes` 广告，服务端按精确 `nodeId` 启用设备路由。 |
| `autoGatewayRoute` | 自动将当前 Wi-Fi IPv4 网关加入为 `/32`（与 `autoWiFiSubnetRoute` 互斥）。 |
| `autoWiFiSubnetRoute` | 自动计算并加入当前 Wi-Fi 接口所在的规范 IPv4 子网。 |
| `advertiseExitNode` | 增加 `0.0.0.0/0` 与 `::/0` 到 `routes`。 |
| `exitPolicy` | 时间（配置/登录后时长、绝对时间）、网络变化、应用关闭（`onAppClose`）退出条件。 |

- **`routes` 与 `wifiRoutes` 分离**：`routes` 是交给 Tailscale 广告并启用的完整集合；`wifiRoutes` 仅包含需要走现场 Wi-Fi 的 LAN 前缀。Exit Node 的默认路由（`0.0.0.0/0`、`::/0`）**绝不**进入 `wifiRoutes`，防止无外网 Wi-Fi 劫持默认出口。
- **快速模板**：救援连接、子网路由、Exit Node、普通节点只是管理端表单预设，底层全部走同一状态机。

---

## 4. 双网络 Socket 绑定（Android + `netstack`）

`RescueNetworkController` 同时监听非 VPN 的 Wi-Fi 与移动数据网络。Wi-Fi 只需具备带网关的默认路由、**不要求** `NET_CAPABILITY_VALIDATED`，因此断了外网的现场 Wi-Fi 依然可用。

在 `cellular` 模式下：
1. **控制面隔离**：Tailscale control / DERP / peer endpoint 仅暴露移动数据接口。
2. **转发面逐 Socket 绑定**：`third_party/tailscale/wgengine/netstack/netstack.go` 中的 `ForwardSocketBinder` 钩子在每次 TCP/UDP 转发前回调 Android：先执行 `VpnService.protect()` 防止流量回环进 TUN，再按目标地址是否命中 `wifiRoutes` 调用 `Network.bindSocket()` 绑定到 Wi-Fi 或移动数据。
3. **Fail-Closed**：要求的物理网络缺失时直接返回错误并关闭转发，**绝不**静默回落到另一张网卡。Wi-Fi 临时断开默认保留会话与路由配置，恢复后自动继续（除非 `exitPolicy` 明确要求退出）。

---

## 5. 持久状态、租约与故障恢复

### 服务端（SQLite WAL + Reaper）
- **实例根密钥**：首次启动生成 32 字节 `pinnode.secret`（一旦存在即作为权威来源），通过 HKDF-SHA-256 分别派生 AES-256-GCM 凭据加密密钥与 PIN HMAC 密钥。
- **清理状态机与 Fencing**：服务端清理持久化 `cleanup_generation`、`cleanup_lease_until` 与 `cleanup_after`。`stop`、到期和 reaper（每 30 秒扫描）均通过原子租约抢占清理权；只有当前有效 generation 的持有人才能落盘终态，防止迟到 worker 覆盖状态。
- **部分失败继续尝试**：清理按“撤路由 → 删设备 → 撤 auth key”顺序执行，资源已不存在视为幂等成功；某一阶段失败会继续尝试安全可行的后续阶段，并交由 reaper 指数/周期重试。

### Android 端（加密持久化 + 生命周期兜底）
- 登录前先将会话与服务器地址写入 `EncryptedSharedPreferences`，绑定成功后转为 `active`。
- 明确停止或触发退出策略时，先同步落盘 `pending cleanup`，再清空本地活跃状态并异步重试远端 `/stop`；只有收到 `stopped` 或 `already-stopped` 才清除待办（收到 `202 cleaning` 则保留待办继续跟踪）。
- **应对 OEM 强杀**：若系统强杀进程未触发生命周期回调，VPN 会随进程断开；启用 `onAppClose` 的会话在下次启动时禁止恢复并直接转为清理待办，同时服务端默认 5 分钟的 `PINNODE_SYNC_LEASE_TTL` 到期后也会自动回收节点。

---

## 6. 管理员可观测性与构建变体

- **Console 与日志**：Console 只查非 `stopped` 活动会话，对 Tailscale 节点状态做 5 秒短缓存与超时降级（故障时标为 `Unknown` 而非阻塞页面）。状态事件与日志事件各自拥有 2048 条内存环形缓冲，支持 SSE `Last-Event-ID` 续传；管理员登出或会话过期时服务端主动推送 `auth-expired` 并关闭连接。客户端日志在上传前和服务端入环前分别脱敏，且严格绑定所属会话。
- **固定服务器构建**：通过 `android/local.properties` 配置 `pinnode.serverUrl`、`pinnode.serverName` 与 `pinnode.serverLocked=true` 可编译固定服务器 APK（包名追加 `.custom`）。URL 仅作构建期界面锁定，**不是机密信息**，访问边界仍完全依赖服务端认证与 HTTPS。
- **上游入口隔离**：为降低同步 Tailscale Android 上游的合并冲突，`ShareActivity` 与 `QuickToggleService` 在 manifest 中禁用，`IPNReceiver` 设为 `exported=false` 仅保留内部通知动作。
