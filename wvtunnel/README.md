# wvtunnel：WebVPN 之上的 WebSocket 隧道

`wvtunnel` 是一个小型 Go 项目，包含：

- `cmd/gateway`：OpenWrt/路由器上的隧道网关。
- `cmd/wvtun`：Win11/Linux 命令行客户端。
- `cmd/wvtungui`：Win11 图形界面客户端（调用 `wvtun.exe` 完成配对和隧道进程管理）。
- `internal/webvpn`：广理 WebVPN 登录、验证码、异地登录确认。
- `internal/tunnel`：隧道策略、签名 WebSocket 协议、帧序号、客户端保活、网关转发、目的网段过滤与重放表。
- `internal/tundev`：Linux/Windows TUN 抽象。
- `internal/clientapp`：客户端配置、策略缓存和启动流程。

当前版本：**网关 v1.5.0、Windows CLI v1.5.0、Windows GUI v1.6.0、LuCI v1.4.0、Android v1.9.2**，隧道协议 **v2**。版本与协议兼容性见下文“版本与协议”。Android 工程与界面细节见 [webvpn-android-tunnel/README.md](../webvpn-android-tunnel/README.md)。

> 文档中的 `10.0.0.10`、`10.0.0.1`、`192.168.1.1`、`192.168.1.100`、`10.200.0.1/24`、`10.200.0.2`、`10.0.0.0/8`、`192.168.1.0/24` 以及 `<gateway_host>`、`<webvpn_proxy_ip>` 等均为**示例占位**，不是真实校内地址。部署时替换为真实 WebVPN 入口、路由器 LAN/WAN、TUN 网段、策略路由与 DNS，真实值只写入部署环境，不要回填仓库。

## 架构

```text
Win11 / Android: wvtun.exe / APK
  -> WebVPN HTTPS 反向代理（HTTPS 只覆盖客户端到 WebVPN 这一段）
  -> GET /wv/config（连接准备时拉取一次策略与 VIP）
  -> WebVPN 反向代理 -> 网关（默认 127.0.0.1:18443，明文 HTTP/WS）
  OpenWrt: wvtun-gateway
  -> WebSocket /wv/ws（WebVPN 的 ws-18443 路径）
  -> TUN wvtun0 (示例 10.200.0.1/24)
  -> 目的网段过滤（仅允许 policy.routes）
  -> NAS 192.168.1.100 / 策略内网段
```

网关 TUN 地址示例 `10.200.0.1/24`，客户端虚拟 IP 由网关分配（示例 `10.200.0.2`），必须落在 `tun_addr` 子网内。客户端的路由、DNS 与 MTU 全部来自网关下发的隧道策略（示例策略为 `10.0.0.0/8` + `192.168.1.0/24`、`dns` 为空、MTU 1400）。网关对上行包按策略目的网段过滤，策略外的包直接丢弃。

客户端启动时会先登录 WebVPN、检查登录状态、通过 WebVPN 访问网关 `/wv/health`，再以 `client_id` 提交配对请求并等待 LuCI 批准，只有取得 token 后才建立隧道。

## 版本与协议

| 组件 | 版本 | 分发包（`dist/`） |
| --- | --- | --- |
| OpenWrt 网关 | v1.5.0 | [wvtunnel-router-arm64-v1.5.0.tar.gz](../dist/wvtunnel-router-arm64-v1.5.0.tar.gz) |
| Windows CLI | v1.5.0 | [wvtunnel-win11-v1.5.0.zip](../dist/wvtunnel-win11-v1.5.0.zip) |
| Windows GUI | v1.6.0 | [wvtunnel-win11-gui-v1.6.0.zip](../dist/wvtunnel-win11-gui-v1.6.0.zip) |
| LuCI 管理页 | v1.4.0 | [wvtunnel-luci-v1.4.0.tar.gz](../dist/wvtunnel-luci-v1.4.0.tar.gz) |

`dist/` 不随公开仓库分发；上述链接指向本工作区的发布产物，公开仓库查看时请以本地发布包或 Release 附件为准。

**协议 v2 不兼容旧版**：

- `ProtocolVersion = 2`。协议 v2 网关不能服务协议 v1 客户端，v2 客户端也不能连接协议 v1 网关；客户端与网关必须同批升级到本表版本。
- 新旧协议差异：每条 WebSocket 二进制消息的加密明文现在是 `8 字节大端 uint64 帧序号 || 原帧集合`，再整体 AES-256-GCM 加密。每个方向、每条连接独立从 1 递增；空批次不发送。接收端严格校验 `seq == expected`，不符即断开并重连，用于防重放与乱序/丢帧检测。
- 帧序号不解决链路窃听；隧道机密性仍由 token 派生的 AES-256-GCM 密钥保证。控制面（HTTP/WS）没有内置 TLS，安全边界见“已知问题与限制”。
- 协议 v1 网关与 v2 客户端、v1 客户端与 v2 网关均不能混用；客户端与网关须同批升级。错误分类为 401（认证失败/重放）与 429（限速/配额）两种，客户端遇 429 退避重试，遇 401 才停止并重新认证/配对。

## 隧道策略

网关配置 `/etc/wvtun/gateway.json` 顶层包含 `policy` 对象：

```json
{
  "version": 1,
  "routes": ["10.0.0.0/8", "192.168.1.0/24"],
  "dns": [],
  "mtu": 1400
}
```

- `routes` 必填，至少一条 IPv4 CIDR；不允许 `0.0.0.0/0`（会接管全部流量并可能造成 WebVPN 回环），不允许重复网段。
- 拒绝与保留网段重叠：`0.0.0.0/8`、`127.0.0.0/8`、`169.254.0.0/16`、`224.0.0.0/4`、`240.0.0.0/4`（含 `255.255.255.255`）。
- `dns` 可为空；元素必须是 IPv4 地址，不能是 `0.0.0.0`/组播/广播，不允许重复，且**每个 DNS 必须落在至少一条 `routes` 内**。
- `mtu` 范围 576–9000；`policy.mtu` 为 0 时继承顶层 `mtu`。
- 每台已配置客户端必须有合法 IPv4 地址（或由 LuCI 分配）；该地址必须在 `tun_addr` 子网内且不能是网络地址或广播地址；`tun_addr` 自身必须是可用 IPv4 CIDR。
- `version` 在 LuCI 检测到策略内容变化时自增。
- 网关 `Normalized` 要求 `policy` 合法：缺少 `policy`、`routes` 为空或上述任一校验失败时网关无法启动/保存失败并回滚。

**下发**：客户端认证后调用 `GET /wv/config`，使用 HMAC 请求头（`X-GZ-Client` / `X-GZ-Ts` / `X-GZ-Nonce` / `X-GZ-Sign`，签名 URI 为 `/wv/config`），返回策略 JSON 和该已认证客户端的 `virtual_ip`。每个连接准备阶段只拉取一次，**不轮询**；WebSocket 内部重连不会再次拉取。旧客户端可忽略 `virtual_ip` 字段（但协议 v2 已不兼容旧客户端）。

**客户端行为**：

- `routes`、DNS、MTU 是路由器下发的隧道策略，客户端只保留“上次下发的策略”作为拉取失败时的兜底，并提示/记录沿用缓存。
- 如果从未收到过策略且拉取失败，客户端拒绝建立隧道；**不存在内置/本地静态回退路由**。成功拉取后覆盖缓存；网关下发的非法策略同样被拒绝应用。
- 策略拉取/配对错误分类：`429` 为限速（可重试，遵守 `Retry-After`），只有 `401` 才表示认证失败并触发重新登录/配对；5xx、408、连接拒绝、EOF、404/502/503（网关重启/反向代理未就绪）均按临时错误退避重试，不丢弃已保存的配对码。
- Windows/Go 侧本地 JSON 不再接受 `routes`/`mtu`/`nas_ip`（旧文件会迁移/剥离这些字段，值被忽略），策略缓存在配置文件旁的 `<配置名>-policy.json`（如 `wvtun-policy.json`）。
- Android 本地隧道配置不再提供路由/MTU 编辑，策略缓存单独保存并显示版本/路由数/MTU；UI 文案为“隧道策略由路由器下发（尚未缓存，连接时获取）”/“隧道策略由路由器下发（上次缓存版本 vN，X 条路由，MTU Y）”。首次连接成功拉取后 UI 立即刷新。
- 连接时客户端用 `/wv/config` 返回的 `virtual_ip` 覆盖本地 TUN 地址（`virtual_ip` 本地字段只作旧版兼容占位）；Android、Windows GUI 与 LuCI 设备列表均只读展示路由器分配的地址，不在客户端编辑。

**网关侧强制过滤**：`internal/tunnel/server.go` 的 `webSocketReader` 在源 IP 校验后检查 `policy.AllowsDestination(dst)`；不在策略网段的上行包直接丢弃，WebSocket 不关闭，仅日志节流输出 `丢弃策略外上行包 client=... src=... dst=... count=N`。仅按目的网段过滤，不做端口过滤；源 IP 伪造校验保留。路由器侧与客户端下发同一份 policy，客户端路由仅决定“发不发进隧道”，服务端过滤决定“能否出隧道”。

**下行包处理**：Android/Go 客户端对下行解密后的帧逐个校验 IPv4 基本合法性，跳过明显非法包并限频计数；拒绝源地址等于自身 VIP 的下行包，拒绝广播/组播目的地址并限频计数；这些场景不主动撕裂会话。AES-GCM/帧解码层损坏仍按协议错误断开重连。Go 侧 TUN 读取字段兼容阻塞语义，Android 侧因 `VpnService` fd 非阻塞需跳过 `EAGAIN` 并计数，两者都记录日志。

**DNS 注意**：DNS 服务器必须落在策略的 `routes` 网段内，否则网关目的地址过滤会丢弃发往它的 DNS 请求，保存/启动校验也会直接拒绝；当前学校 WAN 的 `114.114.114.114`/`8.8.8.8` 不在已配置策略中且不能走隧道，因此当前 `dns` 留空。策略改动保存后网关会重启，已连接客户端要重新断开/连接以再次拉取新策略。

## 隧道协议

- 数据面只保留一条 WebSocket `GET /wv/ws`（`Upgrade: websocket`），旧 `/wv/up`、`/wv/down` 及 HTTP 长轮询/流式协议已删除。
- 握手请求头包含 `X-GZ-Client`、`X-GZ-Ts`、`X-GZ-Nonce`、`X-GZ-Sign`；签名覆盖方法、URI、时间戳、随机数、请求体摘要（空请求体）等，服务端做时间窗与重放校验。
- 每条二进制消息是 AES-256-GCM 加密的帧集合（密钥由 token 派生，nonce 前缀在密文中）；加密明文为 `seq(uint64 大端) || 帧集合`，帧格式为 `uint16 len + IPv4 packet`，单条消息最多 256 包 / 128KiB（WebSocket 读取上限 256KiB）。
- 保活：服务端每 25 秒 Ping，客户端每 25 秒 Ping，双方自动回复 Pong。
- 协议版本：`2`。
- `/wv/health`：`GET/HEAD` 无需认证，只返回 `{"ok":true}`，不再包含服务名/协议版本字段；客户端不得依赖旧字段。
- `/wv/config`、`/wv/health`、`/wv/pair/status` 是 HTTP 控制接口；`/wv/pair/status` 只接受 `GET`，强制要求 `X-GZ-Pair-Code` 请求头。

### 重放表与 429/401

- 网关对每个已认证客户端按 bucket 记录 nonce，TTL 为 2×最大时钟偏差（默认 10 分钟），每客户端最多 1024 条，全局最多 8192 条；超限按 TTL 顺序淘汰最旧条目，桶随客户端删除/过期清理。
- 同一客户端重放表打满时，仅该客户端的请求返回 `429 Too Many Requests` + `Retry-After`（可重试），其他客户端不受影响；重复 nonce 返回 `401`。
- 客户端把 `429` 当作可重试的限速（退避后继续），只有 `401` 才停止当前连接并重新认证/配对；重连不会因为一次 429 被永久判死。

## 配置

### 网关配置 `/etc/wvtun/gateway.json`

```json
{
  "listen": "127.0.0.1:18443",
  "allowed_peers": [],
  "tun": "wvtun0",
  "tun_addr": "10.200.0.1/24",
  "mtu": 1400,
  "pending_file": "/etc/wvtun/pending.json",
  "policy": {
    "version": 1,
    "routes": ["10.0.0.0/8", "192.168.1.0/24"],
    "dns": [],
    "mtu": 1400
  },
  "clients": [
    {
      "id": "win11",
      "token": "<32 字节以上随机 token>",
      "ip": "10.200.0.2"
    }
  ]
}
```

- `listen` 默认 `127.0.0.1:18443`；省略该字段时也使用此默认值。**不要**默认改成 `0.0.0.0:18443`。远程 WebVPN 反向代理直连的配置与风险见“部署 OpenWrt 网关”。
- `allowed_peers` 为可选 IPv4 CIDR 列表（裸 IP 视为 `/32`）；非空时网关只接受来源地址匹配的连接，匹配失败在 HTTP 层拒绝并记录日志。为空表示不启用应用层来源限制，此时应通过回环监听或防火墙限制来源。
- `policy` 为必填顶层字段，规则见上文“隧道策略”。
- `pending_file` 为待审批/待领取记录路径（默认 `/etc/wvtun/pending.json`）。
- `gateway.json`、`pending.json` 权限必须为 `0600`；`pending.json` 以 `[]` 初始化。令牌、`pair_claim_hash` 与 `pair_claim_expires` 随已配对设备保存在 `gateway.json`，不要公开。

### 客户端配置 `wvtun-win11.json` / `wvtun.json`

```json
{
  "mode": "webvpn",
  "webvpn_base_url": "https://<webvpn_host>/",
  "webvpn_username": "",
  "webvpn_password": "",
  "webvpn_password_file": "",
  "gateway_host": "10.0.0.10",
  "gateway_port": 18443,
  "gateway_url": "",
  "client_id": "win11",
  "token": "",
  "tun_name": "wvtun",
  "virtual_ip": "10.200.0.2/24",
  "gateway_ip": "10.200.0.1"
}
```

- 本地仍保留的配置字段：`mode`、`webvpn_base_url`、`webvpn_username`、`webvpn_password`/`webvpn_password_file`、`gateway_host`、`gateway_port`、`gateway_url`（直接模式）、`client_id`、`token`、`tun_name`、`virtual_ip`、`gateway_ip`。其中 `virtual_ip` 仅为兼容占位，连接时以网关下发值为准。
- `routes`、`mtu`、`nas_ip` 不再接受：旧文件会迁移/剥离这些字段，值被忽略。隧道策略只来自网关下发，客户端缓存位于 `<配置名>-policy.json`（例如 `wvtun-policy.json`）。
- `client_id` 是设备标识，新设备应使用唯一值；网关批准时分配 `virtual_ip` 和 `token`。
- 配对时 WebVPN 用户名/密码可来自配置，也可在终端输入；配对成功后 Windows 客户端会把账号、密码和 token 写回配置文件（**密码为明文**），以便下次自动登录。不想保存密码时，删除 `webvpn_password` 字段，或改用 `webvpn_password_file` / 环境变量 `WVTUN_WEBVPN_PASSWORD` 并在启动时输入。
- 出厂配置的 `token` 为空；首次使用必须完成配对。

## 配对流程

端点：`GET /wv/pair/status?id=<client_id>`，请求头 `X-GZ-Pair-Code: <pairCode>`；`pair_hint = SHA-256(pairCode)` 十六进制前 8 位。客户端在屏幕上显示该 8 位核对码，LuCI 待审批卡片显示同一值，批准时必须输入。

1. 客户端登录 WebVPN，检查 `GET /` 仍处于登录状态。
2. 通过 WebVPN 代理 URL 请求网关 `GET /wv/health`，确认网关可达且返回 `{"ok":true}`。
3. 客户端生成随机 32 字节配对码（64 个十六进制字符），携带 `X-GZ-Pair-Code` 调用 `GET /wv/pair/status?id=<client_id>` 提交/轮询；网关仅在 `/etc/wvtun/pending.json` 记录配对码 SHA-256 哈希。**配对码在一次配对会话（重试、重建、进程重启）内保持稳定**：Android 加密持久化、成功领取后清除；Go 控制台进程内复用同一配对码等待最多 15 分钟（可 Ctrl+C），并打印 8 位核对码（`pair_hint=xxxxxxxx`，或 `核对码/界面 PAIR-xxxxxxxx`，LuCI 只填后 8 位）。
4. 未配对时响应 `200 {"approved":false,"pair_hint":"xxxxxxxx"}`，并把 pending 写入 `pending.json`（首次/新 ID 立即落盘，`last_seen`/`count` 最多每 5 秒刷写一次；持久化失败 fail-closed 返回 500）。同一设备 ID 被不同配对码占用且尚未超过 pending TTL 时返回 `409 pair_code_conflict`；未认证请求过频返回 `429`（带 `Retry-After`）。
5. 管理员在 LuCI 核对设备 ID、来源地址、pending 新鲜度（`last_seen` ≤ 30 秒）与 8 位核对码后输入核对码批准。持续轮询的 pending 不会因等待时间长而失效；`first_seen` 只作展示，连续 10 分钟没有轮询的记录由网关按 TTL 清理。批准时网关分配虚拟 IP、生成 token、写入 `gateway.json`（含 `pair_claim_hash` 与 `pair_claim_expires = now + 300s`，记录 `pair_claim_hint`）并重启；陈旧 pending、非法 `pair_hash`（必须 64 位十六进制）、核对码不匹配或虚拟 IP 非法都会拒绝，不修改配置、不重启。
6. 批准后 **5 分钟内**客户端以同一配对码领取：`200 {"approved":true,"client_id":...,"token":...,"virtual_ip":...,"gateway_url":...,"pair_hint":...}`。**领取成功不会清除 claim，也不改写磁盘**；响应丢失、网络抖动或网关重启后，只要 `now ≤ pair_claim_expires`，同一配对码可幂等重试并得到相同结果（服务从 `gateway.json` 重载 claim）。
7. 超过 5 分钟未领取：返回 `410 pair_claim_expired`，保留 claim 信息；客户端继续轮询并提示管理员在 LuCI 对该设备点「重新批准」（`POST /reapprove`，不删除设备），重新批准把 `pair_claim_expires` 延后 5 分钟并重启网关，客户端随后凭原配对码领取成功。
8. 已配对但配对码不匹配/无有效 claim：返回 `409 already_paired`，不泄露期望的核对码；需管理员「重新批准」或删除设备后重新配对。
9. 客户端在连接准备阶段调用 `GET /wv/config` 拉取一次隧道策略与虚拟 IP（失败时仅可使用上次下发的策略缓存，无缓存则拒绝连接），随后通过 WebVPN 的 `ws-18443` 路径连接网关签名 WebSocket `/wv/ws` 建立隧道。
10. 客户端重试：Android/Go 对超时、408、429、5xx、连接拒绝、EOF、404/502/503（网关重启/反代未就绪）采用 2s→4s→8s→10s（带抖动）退避，不换配对码；`410` 继续轮询并提示等待重新批准；`409` 不换码并提示管理员处理；只有 `/wv/config` 返回 `401` 才重新登录并重新配对。Android 不使用“从发起时刻起固定 5 分钟”的硬超时。

## 构建

环境变量示例（按本机工具链替换）：

```bash
export PATH=<toolchain-dir>/go/bin:$PATH
export GOPATH=<toolchain-dir>/gopath
export GOCACHE=<toolchain-dir>/gocache
export GOMODCACHE=<toolchain-dir>/gopath/pkg/mod
```

测试与静态检查：

```bash
cd wvtunnel
go test -race ./...
go vet ./...
```

交叉编译：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o wvtun-gateway ./cmd/gateway
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o wvtun.exe ./cmd/wvtun
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '-s -w -H=windowsgui' -o wvtun-gui.exe ./cmd/wvtungui
```

分发包（由发布流程生成，`dist/` 不入库）：[wvtunnel-win11-gui-v1.6.0.zip](../dist/wvtunnel-win11-gui-v1.6.0.zip)（GUI）、[wvtunnel-win11-v1.5.0.zip](../dist/wvtunnel-win11-v1.5.0.zip)（CLI）、[wvtunnel-router-arm64-v1.5.0.tar.gz](../dist/wvtunnel-router-arm64-v1.5.0.tar.gz)（网关，含 init 脚本与配置模板）、[wvtunnel-luci-v1.4.0.tar.gz](../dist/wvtunnel-luci-v1.4.0.tar.gz)（LuCI）。包内 `wintun.dll` 来自 Wintun 官方发布包。

三端 UI 统一按简洁风格：浅灰背景、白色卡片、海军蓝文字、橙色主按钮；Android 按多级页面重构，Windows GUI 为纯 Win32 自绘，LuCI 重排为同一视觉语言。Android 图标采用 CatMash 纯橘胖猫与自适应分层。

## 部署 OpenWrt 网关

路由器示例：OpenWrt 25.12.2，aarch64，LAN 示例 `192.168.1.1`，WAN/网关示例 `10.0.0.10`。仓库提供可直接安装的模板与脚本：

- `wvtunnel/openwrt/etc/init.d/wvtun`
- `wvtunnel/openwrt/etc/wvtun/gateway.json`
- `wvtunnel/openwrt/etc/wvtun/pending.json`

**安装步骤**（真实值只写入路由器，不要提交到仓库）：

1. 安装依赖（按固件实际包名）：`kmod-tun`；`iptables` 或 `nftables`（init 脚本会在 `iptables` 可用时 best-effort 配置 NAT）；`jsonfilter`；LuCI 需要 Lua 控制器运行时（如 `luci-lua-runtime`/`luci-compat`，按固件确认）。
2. 上传 `wvtun-gateway` → `/usr/bin/wvtun-gateway`；从分发包或仓库复制 `etc/init.d/wvtun` → `/etc/init.d/wvtun`、`etc/wvtun/gateway.json` → `/etc/wvtun/gateway.json`、`etc/wvtun/pending.json` → `/etc/wvtun/pending.json`。升级时保留已有 `gateway.json`，但需确认 `policy`、`listen`、`tun_addr` 等已升级为合法值。
3. 编辑 `/etc/wvtun/gateway.json`：至少确认 `listen`（默认 `127.0.0.1:18443`）、`tun_addr`、`mtu`、`policy`、`pending_file`，以及 `clients`（初始 `[]`，由配对流程写入）。模板中的示例策略与地址必须按真实环境替换。
4. 设置权限并启用：

```sh
chmod 755 /usr/bin/wvtun-gateway /etc/init.d/wvtun
chmod 600 /etc/wvtun/gateway.json /etc/wvtun/pending.json
/etc/init.d/wvtun enable
/etc/init.d/wvtun restart
```

5. 检查：

```sh
/etc/init.d/wvtun status
ip -4 addr show wvtun0
logread | grep wvtun-gateway
curl -s http://127.0.0.1:18443/wv/health   # 期望 {"ok":true}
```

`init` 脚本（procd）会校验 `gateway.json`、准备 TUN 设备节点、启用 IPv4 转发、在可用时创建 NAT 并启动 `/usr/bin/wvtun-gateway`；具体以脚本内容为准。它**不会**把 18443 对 WAN 开放。

### 防火墙与远程 WebVPN 反向代理

- 默认 `listen` 为 `127.0.0.1:18443`，网关仅本机可访问；不要把“在 WAN 开放 TCP 18443”当作部署步骤。如旧部署按旧版文档添加过 `src='wan'`、`dest_port='18443'`、`target='ACCEPT'` 的规则，请删除。
- 把 `wvtun0` 加入防火墙的 `lan`（受信）区域，或按实际拓扑配置转发/NAT；init 脚本的 NAT 是 best-effort，最终以路由器防火墙配置为准。
- **WebVPN 反向代理在远端时**：
  - 优先在本机部署反向代理，或从 WebVPN 侧建立 SSH 隧道/端口转发到 `127.0.0.1:18443`；对暴露到非回环地址的入口做 TLS 终止。这样控制面不需要直接暴露在不可信网络。
  - 若必须远程直连：把 `listen` 改为明确的绑定地址（如 `<gateway_host>:18443`，示例 `10.0.0.10:18443`），在 `gateway.json` 设置 `allowed_peers` 为真实 WebVPN 反向代理出口地址（示例 `["<webvpn_proxy_ip>/32"]`），并在防火墙只放行该真实源地址到 18443（例如 `src='wan'`、`src_ip='<webvpn_proxy_ip>'`、`proto='tcp'`、`dest_port='18443'`、`target='ACCEPT'`）。不要用 `0.0.0.0:18443` + 全网放行。
  - **明文风险**：网关只提供明文 HTTP/WS，没有内置 TLS；WebVPN 入口的 HTTPS 只保护客户端到 WebVPN 这一段，WebVPN 反代到网关这一段上的 `pairCode`、token、`pair_hint` 可能被路径观察者读取。帧序号只防重放，不防窃听；部署方应把这段链路视为受信链路并优先使用 SSH 隧道/本机反代/TLS 终止。不要把明文 HTTP 称为安全连接。

### LuCI 管理页

源码位于 `openwrt/luci/`，分发包为 [wvtunnel-luci-v1.4.0.tar.gz](../dist/wvtunnel-luci-v1.4.0.tar.gz)。路由器上的文件位置：

```text
controller/wvtun.lua    -> /usr/lib/lua/luci/controller/wvtun.lua
view/wvtun/overview.htm -> /usr/lib/lua/luci/view/wvtun/overview.htm
static/wvtun/wvtun.css  -> /www/luci-static/resources/wvtun/wvtun.css
static/wvtun/wvtun.js   -> /www/luci-static/resources/wvtun/wvtun.js
```

安装步骤：

```sh
mkdir -p /usr/lib/lua/luci/view/wvtun /www/luci-static/resources/wvtun
cp controller/wvtun.lua /usr/lib/lua/luci/controller/wvtun.lua
cp view/wvtun/overview.htm /usr/lib/lua/luci/view/wvtun/overview.htm
cp static/wvtun/wvtun.css /www/luci-static/resources/wvtun/wvtun.css
cp static/wvtun/wvtun.js /www/luci-static/resources/wvtun/wvtun.js
chmod 644 /usr/lib/lua/luci/controller/wvtun.lua \
  /usr/lib/lua/luci/view/wvtun/overview.htm \
  /www/luci-static/resources/wvtun/wvtun.css \
  /www/luci-static/resources/wvtun/wvtun.js
lua -e "assert(loadfile('/usr/lib/lua/luci/controller/wvtun.lua'))"
```

页面地址：`/cgi-bin/luci/admin/services/wvtun`。页面在 CatMash 统一简洁风格下展示运行状态、待审批/已批准设备（含路由器分配的虚拟 IP、claim 状态与 8 位核对码）与“隧道策略”卡片。接口：

- `GET /data`：网关状态、已配对设备（不含明文令牌，仅返回 `has_token`、`pair_claim_hint` 与 claim 过期时间）、待审批设备（不含完整 `pair_hash`，仅 `pair_hint`、`last_seen`/`first_seen`/`count`/`stale`/`expired`）与当前策略。
- `POST /approve`（带 LuCI CSRF token）：必须携带 `pair_hint`，校验核对码与 pending 前缀一致、`pair_hash` 为 64 位十六进制、`last_seen` ≤ 30 秒、虚拟 IP 合法（`first_seen` 只作展示，不作为过期条件）；在 POSIX `fcntl` 锁保护下写 `/etc/wvtun/gateway.json`（含 5 分钟 `pair_claim_hash`/`pair_claim_expires`）并重启 `wvtun`，失败自动回滚。校验失败返回 400/409 错误，不修改配置、不重启。
- `POST /reapprove`（带 LuCI CSRF token）：对已配对设备的合法 `pair_claim_hash` 重新设置 5 分钟 `pair_claim_expires`，保留设备不删除，重启网关，失败回滚；用于 `410 pair_claim_expired` 恢复。
- `POST /reject`（带 LuCI CSRF token）：删除待审批记录。
- `POST /remove`（带 LuCI CSRF token）：删除已配对设备（从 `/etc/wvtun/gateway.json` 移除）并重启 `wvtun` 使令牌立即失效；重启失败自动回滚。若清空最后一台设备，写回显式 `"clients":[]`，需网关 v1.4.0+（当前 v1.5.0 满足）。
- `POST /reveal`（带 LuCI CSRF token）：按需读取单台已配对设备的明文令牌（用于“显示令牌”/“复制令牌”）。
- `POST /policy`（带 CSRF token）：写入 `policy` 并重启 `wvtun`（校验规则见“隧道策略”，解析失败拒绝覆盖；策略内容变化时 `version` 自增；保存或重启失败回滚到保存前的完整配置）。
- 文件锁：Go 网关与 LuCI 共享 POSIX `fcntl` 锁；锁不可用或加锁失败时 fail-closed（返回错误，不执行无锁读改写）。`gateway.json`/`pending.json` 始终保持 `0600`。

待审批设备依赖网关 v1.5.0 的配对轮询：客户端请求 `/wv/pair/status` 时网关会写入 `pending.json`；只部署新 LuCI 包但使用旧网关时，页面不会出现新的待审批设备，且新字段不可用。

## 真实链路验证

以下为**历史版本**（协议 v1）的实测记录，不代表当前 v2 版本已实机验证：

- 2026-12-30，网关 v1.2.0 + Android v1.7.0 + Win11 客户端：策略下发、`GET /wv/config`、上行目的网段过滤与 LuCI 保存重启均验证通过（策略示例 `10.0.0.0/8`、`192.168.1.0/24`，MTU 1400）；当时 Android 82 项测试 0 失败 1 跳过。
- 2026-12-30 23:54，网关 v1.3.0 + Android v1.8.0：路由器下发 `virtual_ip=10.200.0.4`，`ip route get 10.0.1.10` 走 tun0，`ping 10.0.1.10` 与 `ping 192.168.1.100` 均 2/2；Android 当时 94 项测试（93 通过、1 跳过）。
- WebSocket 长连接稳定性（WebVPN `ws-` 路径，临时回显服务）：连续 30 分钟 0 错误、0 断线；空闲 300 秒后仍可收发；59 次 ping 平均约 1 ms、最大 5 ms；30 次大包平均约 24 ms（1MiB 最大 107 ms）。
- 当时网关默认监听为 `0.0.0.0:18443`，当前 v1.5.0 已改为默认 `127.0.0.1:18443`；旧日志中的 `gateway listening on 0.0.0.0:18443` 仅为历史记录。

当前 v2 版本的配对生命周期、claim 重试/重新批准、帧序号与 429/401 分类由 Go/Lua/Android 单元测试覆盖；真实路由器、Android 真机与 Windows 实机的端到端验证仍待完成（尤其 Windows Wintun/netsh/UAC/控制台交互）。

## 已知问题与限制

- Win11 客户端的 Wintun/netsh/UAC 与控制台验证码/`NEED_CONFIRM` 交互尚未在真实 Windows 上验证（仅交叉编译通过）；GUI v1.6.0 已把配对/验证码/批准放到可交互控制台，仍需实机走查。
- **明文边界**：控制面 `/wv/pair/status`、`/wv/config`、`/wv/health` 与 WebSocket 均为明文 HTTP/WS，网关没有内置 TLS。密码/token/`pair_hint` 在 WebVPN 反代到网关的链路上可能被路径观察者读取；默认回环监听、`allowed_peers`、防火墙源限制、SSH 隧道/本机反代/TLS 终止是缓解手段，不是“已加密”的证明。
- 帧序号 v2 解决重放/乱序，不解决窃听；重放表按客户端分桶（1024/8192、TTL 10 分钟），单客户端超限只 429，重复 nonce 401。
- Windows 客户端配对后会在配置文件中**明文保存** WebVPN 密码；请保护 `wvtun.json`（建议仅当前用户可读），或删除 `webvpn_password` 字段/改用密码文件或环境变量后每次启动手工输入。Android 使用 Keystore AES-256-GCM 加密保存配置、密码与 token，`allowBackup=false`；待配对码配对期间加密保存、成功后清除。
- 网关默认只监听 `127.0.0.1:18443`；远程 WebVPN 反代直连时需显式改 `listen` 并配置 `allowed_peers`/防火墙，且要接受明文风险；不要把 `0.0.0.0` 监听与无源限制当作部署方式。
- 旧版（协议 v1）客户端/网关不兼容；Android 旧格式设备 ID 升级后会生成新的 `android-<32 hex>` 身份并需重新配对。
- 单 WebVPN 账号同时在线会触发 `NEED_CONFIRM`；多设备共享方案未实现。
- 仅支持 IPv4。
- 隧道只允许策略 `routes` 内的目的地址；仅按目的网段过滤，不做端口过滤。策略 `dns` 中的服务器也必须位于 `routes` 内，否则保存/启动被拒绝（当前 `dns` 留空）。
- 网关 token 泄露即需在 LuCI 删除该设备并重新配对；当前未实现令牌轮换。
- 强制关闭客户端窗口可能留下 `store=active` 路由，重启后清除。
- LuCI 删除最后一台设备需搭配网关 v1.4.0+（当前 v1.5.0 满足）；旧版网关会校验至少 1 个客户端并回滚。
- 仓库中 `dist/` 被忽略，分发包与 `SHA256SUMS.txt` 由发布流程生成。
