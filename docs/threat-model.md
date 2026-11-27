# PinNode 威胁模型

## 1. 保护资产与信任边界

| 资产 | 存储位置 | 核心保护措施 |
| --- | --- | --- |
| **Tailscale OAuth / API 凭据** | 服务端 SQLite 密文 | AES-256-GCM 加密；实例根密钥与数据库分离；绝不回显给浏览器或下发到手机 |
| **管理员密码与会话** | 服务端 SQLite / 浏览器 Cookie | Argon2id 加盐哈希；令牌仅存 SHA-256 摘要；`HttpOnly` + `SameSite=Strict` + CSRF + 同源校验；PoW 与限速退避 |
| **一次性 Auth Key** | 单次供应响应 | 10 分钟过期、`reusable=false`、`preauthorized=true`、带受管 tag；明文不入长久会话表 |
| **6 位配对 PIN** | 管理员与手机间临时传递 | CSPRNG 生成、5 分钟过期、单次原子消费；服务端仅存 HMAC 摘要与密文展示材料 |
| **Session Bearer Token** | 手机加密存储 / 服务端摘要 | 高熵随机令牌；仅用于当前绑定会话的读写、同步与停止 |
| **受管配置与路由** | 服务端、Android、控制面 | 最多 16 条规范 CIDR；精确 `nodeId` 操作；退出自动清空路由并删机 |
| **现场 LAN 网络** | Wi-Fi 后端 | 仅向管理员显式授权的 `wifiRoutes` 转发，缺失网卡时 fail-closed |

---

## 2. 安全控制机制

### 2.1 管理员认证与凭据隔离
- **防抢注**：首次管理员注册默认仅允许本机 `loopback`；远程初始化需显式开启 `PINNODE_ALLOW_REMOTE_SETUP=true` 并走 HTTPS。数据库通过单例约束与原子插入防止并发抢注。
- **密码与防爆破**：要求至少 15 字符，使用 Argon2id（19 MiB 内存、2 次迭代、并行度 1）加独立随机盐。注册与登录前需先解出与来源绑定、2 分钟有效、一次性消费的 SHA-256 PoW，并叠加来源/账号限速与持久化递增退避。
- **会话与写保护**：32 字节随机会话令牌仅以 SHA-256 摘要存库；浏览器 Cookie 启用 `HttpOnly`、`SameSite=Strict`（HTTPS 下加 `Secure`），所有管理写接口额外校验 `Origin` 与 `X-CSRF-Token`。
- **密钥分离**：首次启动生成独立 32 字节实例根密钥 `pinnode.secret`（文件存在后不可被环境变量覆盖），经 HKDF-SHA-256 派生互不复用的 **AES-256-GCM 凭据加密密钥** 与 **PIN HMAC 密钥**。
- **最小权限 OAuth**：推荐为长期部署使用 tag 限权的 OAuth Client（`auth_keys`、`devices:core`、`devices:routes`），并限定仅可签发 `tag:pinnode`（正式版）或 `tag:pinnode-test`（Debug 版）；90 天 API Access Token 仅建议用于临时测试。

### 2.2 设备绑定与精确回收
- 每次供应生成不可预测的 `provisioningHostname`；设备加入后服务端必须核对创建时间、主机名、预期 tag 与 `isEphemeral=false`，并通过数据库唯一约束绑定精确 `nodeId` 后才允许设置静态 IP、启用路由或恢复自定义主机名。
- 路由更新、撤销与设备删除均以精确 `nodeId` 为准，绝不按主机名或 tag 模糊操作。
- 设备虽为 `ephemeral=false`（以保证正常保活语义），但退出时会执行“置空路由 → 删除 Tailscale 设备 → 撤销残留 auth key”的完整清理链，并由服务端 lease/reaper 兜底。

### 2.3 路由边界与双网络防串网
- **路由规范化**：拒绝非网络地址与超出 16 条的 CIDR；默认路由（`0.0.0.0/0`、`::/0`）仅在 `advertiseExitNode=true` 时允许；`autoGatewayRoute` 与 `autoWiFiSubnetRoute` 互斥。
- **Exit Node 隔离**：`routes` 与 `wifiRoutes` 严格分离，避免 Exit Node 默认路由误绑到无外网的现场 Wi-Fi。
- **防回环与 Fail-Closed**：`cellular` 模式下控制面仅选移动数据；转发 socket 先经 `VpnService.protect` 排除 VPN 回环，再按目标前缀逐 FD 绑定 Wi-Fi 或移动数据；目标物理网络缺失时直接报错拒绝，不静默回落。

### 2.4 持久退出与管理监控安全
- **耐久待办**：Android 在登录前即落盘会话信息，触发停止时先写加密 `pending cleanup` 再执行退出；若遭 OEM 强杀跳过回调，`onAppClose` 会话下次启动禁止恢复并立即补做清理，服务端租约到期后也会接管清理。
- **SSE 与日志脱敏**：Console/日志 SSE 在发送事件、心跳和恢复前均重新核验管理员会话，失效时发送 `auth-expired` 并断开；日志在手机端与服务端入环前做二次脱敏（过滤 `Authorization`、Cookie、token、PIN、secret 等），且仅存进程内环形缓冲。
- **固定服务器 APK 边界**：`serverLocked=true` 仅在 UI 层隐藏和锁定服务器地址，**不将其视为机密**；任何人都可从 APK 中提取该 URL，真正的访问控制仍由 HTTPS 与服务端认证承担。

---

## 3. 残余风险与当前验证边界

- **6 位 PIN 在线猜测**：PIN 熵值有限，安全性高度依赖 HTTPS、管理员发码控制以及应用层 + 反向代理外层限流。
- **PoW 与已知账号 DoS**：PoW 只能提高自动化成本，无法阻止针对已知管理员账号的锁定攻击，公网部署仍需反向代理访问控制与审计。
- **数据库与根密钥同时泄露**：若 `pinnode.db` 与 `pinnode.secret` / `PINNODE_INSTANCE_KEY` 同时泄露，已存 Tailscale 凭据可被还原；两者必须分开备份与授权。反之若根密钥丢失，既有凭据与清理任务将失效。
- **上游 API 故障残留**：Tailscale 控制面长期不可达时，可能短暂残留离线节点或路由；需依赖持久化清理队列及定期审计受管 tag 设备。
- **Wi-Fi 断网对已有连接的影响**：Wi-Fi 丢失会阻止新建转发 socket，但已建立的长连接没有统一注册表保证瞬时掐断。
- **硬件与偏好验证边界**：`cellular` 双网络路径已在 Android 16 参考设备上做过端到端测试，但未做路由器侧抓包，不能直接外推到所有厂商 ROM、基带与 IPv6 拓扑；物理开机自启与部分高级偏好（如 `runSSHServer`、`runWebClient`、`appConnector`）尚未在真实 tailnet 完成逐项全覆盖实测。
