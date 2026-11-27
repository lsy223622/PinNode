# PinNode Provisioning Server

PinNode Server 是整个系统的控制面：负责管理员认证、Tailscale 凭据加密存储、一次性 6 位 PIN 签发与兑换、受管设备绑定、精确路由启用与回收。

---

## 1. 本地开发与调试

服务端直接从进程环境变量读取配置，**不会**自行解析 `.env` 文件。本地启动前先复制并导入环境变量：

```bash
cp .env.example .env
set -a && . ./.env && set +a

go test ./...
go run .
```

| 构建模式 | 启动命令 | 默认监听端口 | 受管节点 Tag | 访问日志 |
| --- | --- | --- | --- | --- |
| **Release** | `go run .` / `./pinnode-server` | `:6633` | `tag:pinnode` | 关闭 |
| **Debug** | `go run -tags debug .` | `:6634` | `tag:pinnode-test` | 开启脱敏访问日志 |

- 使用 `PINNODE_LISTEN_ADDR` 可覆盖默认端口；Debug 与 Release 默认端口错开，可在同一台机器并行运行。
- 默认 SQLite 路径为 `data/pinnode.db`（相对工作目录）。建议开发时固定在 `server/` 目录启动，生产环境则务必使用绝对路径。

---

## 2. 生产部署（systemd + Nginx HTTPS 反代）

仓库已提供可直接套用的配置模板：[`deploy/pinnode.service`](../deploy/pinnode.service) 与 [`deploy/nginx.conf`](../deploy/nginx.conf)。

### 部署步骤

1. **编译或下载二进制**：
   ```bash
   cd server
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o pinnode-server .
   ```
   （或从 GitHub Releases 下载 `pinnode-server-v<version>-linux-amd64-<commit>.tar.gz`，核对 `.sha256` 后解压其中的 `pinnode-server`。）

2. **创建专用账号与目录**：
   ```bash
   sudo useradd --system --no-create-home --shell /usr/sbin/nologin pinnode
   sudo install -d -m 700 -o pinnode -g pinnode /var/lib/pinnode
   sudo install -d -m 750 -o root -g pinnode /etc/pinnode
   sudo install -m 750 -o root -g pinnode pinnode-server /usr/local/lib/pinnode/pinnode-server
   ```

3. **配置 `/etc/pinnode/pinnode.env`**（权限设为 `0640`，属主 `root:pinnode`）：
   ```bash
   PINNODE_LISTEN_ADDR=127.0.0.1:6633
   PINNODE_TAILNET=your-tailnet.example
   PINNODE_DATABASE_PATH=/var/lib/pinnode/pinnode.db
   PINNODE_SECRET_PATH=/var/lib/pinnode/pinnode.secret
   PINNODE_ALLOW_REMOTE_SETUP=false
   PINNODE_TRUSTED_PROXY_CIDRS=127.0.0.1/32,::1/128
   ```
   > [!IMPORTANT]
   > 只有当 TCP 直连来源在 `PINNODE_TRUSTED_PROXY_CIDRS` 白名单内时，服务端才会采信 `X-Forwarded-For` 和 `X-Forwarded-Proto`。如果反代跑在另一台机器或独立容器网桥，请填写真实的代理来源 CIDR。

4. **配置 HTTPS 反向代理与 systemd**：
   - 将 [`deploy/nginx.conf`](../deploy/nginx.conf) 填入实际域名和证书路径（已关闭 `proxy_buffering` 以支持 SSE）。
   - 安装 [`deploy/pinnode.service`](../deploy/pinnode.service) 并启动：
     ```bash
     sudo cp deploy/pinnode.service /etc/systemd/system/pinnode.service
     sudo systemctl daemon-reload
     sudo systemctl enable --now pinnode
     ```

5. **验证健康状态**：
   ```bash
   curl https://pinnode.example/healthz
   # {"status":"ok"}
   ```

---

## 3. 首次初始化与 Tailscale 凭据

### 管理员注册
- 首次打开 `/` 或 `/admin` 会进入初始化页面，密码至少 **15 个字符**（Argon2id 加盐哈希）。
- 默认只允许从本机 `loopback` 完成首次注册；远程服务器可通过 `ssh -L 6633:127.0.0.1:6633 user@server` 转发到本机访问 `http://127.0.0.1:6633/`。完成后保持 `PINNODE_ALLOW_REMOTE_SETUP=false`。
- 登录受 SHA-256 PoW、来源/账号限速、持久化递增退避保护；会话使用 `HttpOnly` + `SameSite=Strict` Cookie（HTTPS 下附带 `Secure`），写操作额外校验同源和 `X-CSRF-Token`。

### 添加 Tailscale 凭据与内置模板
- **推荐使用 OAuth Client**：需要 `auth_keys`、`devices:core`、`devices:routes` 三个 Scope，并限制只能签发当前构建对应的 tag（Release 为 `tag:pinnode`，Debug 为 `tag:pinnode-test`）。短期 access token 到期前会自动刷新，client secret 以 AES-256-GCM 密文落库，绝不回显给浏览器。
- **API Access Token（`tskey-api-...`）**：最长 90 天，适合临时测试。
- 生成 PIN 时选定的 `credentialId` 会持久化到会话记录中，后续设备绑定、路由更新与退出清理都锁定使用同一份凭据。

后台提供四种快速模板（底层共用同一个状态机）：
- **救援连接**：`networkMode=cellular`，自动发布当前 Wi-Fi 网关 `/32`。
- **子网路由**：`networkMode=default`，自动发布当前 Wi-Fi IPv4 子网。
- **Exit Node**：发布 `0.0.0.0/0` 与 `::/0`（默认路由不会进入 `wifiRoutes`）。
- **普通节点**：`networkMode=default`，接受 tailnet DNS/路由，不发布 LAN。

---

## 4. 数据、实例根密钥与部署边界

### 实例根密钥（`pinnode.secret`）
- 首次启动会在数据库旁生成 32 字节根密钥（默认 `data/pinnode.secret`），并通过 HKDF-SHA-256 分别派生 **凭据加密密钥（AES-256-GCM）** 和 **PIN HMAC 密钥**。
- **权威性规则**：一旦数据库旁的 `pinnode.secret` 存在，它就是该实例的唯一权威密钥来源；进程环境里残留的 `PINNODE_SECRET_PATH`、`PINNODE_INSTANCE_KEY`、`PINNODE_CREDENTIAL_KEY` 或 `PINNODE_CODE_PEPPER` 均**不会**覆盖它。若该文件损坏，服务端会直接拒绝启动。
- 仅在“首次全新部署且数据库旁尚无密钥文件”时，可通过 `PINNODE_INSTANCE_KEY`（Base64 32 字节）或 `PINNODE_SECRET_PATH` 指定密钥来源。

### 单实例边界
- SQLite 运行在 WAL 模式下，面向**单实例**部署。多实例横向扩展需改用共享事务数据库，并将应用层限流迁至共享存储或统一放在反向代理层。
- 数据库会永久保留历史会话记录，不自动删除（管理员可通过 `GET /v1/sessions?limit=100` 查询）。

---

## 5. 日常运维：轮换、备份恢复与密码重置

### 凭据同 ID 轮换
1. 在管理页选中已有凭据，点击 **轮换所选凭据**。
2. 输入同一 tailnet 下具备对应 tag 权限的新凭据，点击 **验证并轮换**。
3. 验证通过后，原 `credentialId`、既有 PIN、活动会话和待清理任务全部保持关联不变，OAuth 缓存同步刷新；验证失败则保留旧凭据。
4. 确认既有节点状态查询、路由操作和清理正常后，再到 Tailscale 控制台吊销旧凭据。

### 一致性在线备份与恢复
因为 SQLite 开启了 WAL，**严禁直接拷贝运行中的 `.db` 文件**（可能丢失未 checkpoint 的事务）。请使用内置的 `backup` 子命令（底层调用 `VACUUM INTO`，目标文件不可已存在）：

```bash
sudo -u pinnode env PINNODE_DATABASE_PATH=/var/lib/pinnode/pinnode.db \
  /usr/local/lib/pinnode/pinnode-server backup --output /var/lib/pinnode/backup-20261128.db
```

> [!WARNING]
> **必须成对备份、分开存放**：`backup` 只导出数据库快照，不包含 `pinnode.secret`。恢复时必须把快照与对应的 `pinnode.secret` 一起放入**全新的空目录**（不要覆盖带有旧 `-wal`/`-shm` 的目录），并用对应版本的二进制启动。如果根密钥丢失，库内所有 Tailscale 凭据将无法解密。

### 忘记管理员密码（本机重置）
先停止服务避免并发写入，再通过标准输入注入新密码（15–128 字符），避免密码留在命令历史中：

```bash
sudo systemctl stop pinnode
systemd-ask-password 'PinNode new administrator password:' | \
  sudo -u pinnode env PINNODE_DATABASE_PATH=/var/lib/pinnode/pinnode.db \
  /usr/local/lib/pinnode/pinnode-server admin-reset-password --username owner --password-stdin
sudo systemctl start pinnode
```

该命令只更新指定管理员的密码、重置登录退避并撤销所有既有管理员 Cookie 会话，不会改动活动节点、Tailscale 凭据或实例根密钥。

---

## 6. 管理控制台与实时日志

- **Console 状态**：通过 `/v1/admin/console` 与 SSE `/v1/admin/console/stream` 实时展示待兑换 PIN、活动会话、Tailscale 在线状态（基于 `connectedToControl`）以及六种健康状态（`Healthy`、`Warning`、`Offline`、`Unknown`、`Ending`、`Cleaning`）。控制面查询带短时缓存与超时降级，不会阻塞页面。
- **实时日志**：通过 `/v1/admin/logs/recent` 与 SSE `/v1/admin/logs/stream` 查看服务端与客户端结构化日志。状态事件和日志事件各自拥有最多 2048 条的内存环形缓冲（共享递增序列，支持 `Last-Event-ID` 断线续传；管理员会话失效时流会发送 `auth-expired` 并关闭）。
- **日志边界**：日志不落 SQLite 也不依赖外部队列，进程重启即清空。生产环境如需长期审计，请结合 `journald` 或外部日志采集。
