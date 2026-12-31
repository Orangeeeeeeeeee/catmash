# wvtunnel：WebVPN 之上的 WebSocket 隧道

`wvtunnel` 是一个小型 Go 项目，包含：

- `cmd/gateway`：OpenWrt/路由器上的隧道网关。
- `cmd/wvtun`：Win11/Linux 命令行客户端。
- `cmd/wvtungui`：Win11 图形界面客户端（调用 `wvtun.exe` 完成配对和隧道进程管理）。
- `internal/webvpn`：广理 WebVPN 登录、验证码、异地登录确认。
- `internal/tunnel`：隧道策略、签名 WebSocket 协议、客户端保活、网关转发与目的网段过滤。
- `internal/tundev`：Linux/Windows TUN 抽象。
- `internal/clientapp`：客户端配置、策略缓存和启动流程。

## 架构

```text
Win11 / Android: wvtun.exe / APK
  -> WebVPN HTTPS 反向代理
  -> GET /wv/config（连接准备时拉取一次策略）
  OpenWrt: wvtun-gateway
  -> WebSocket /wv/ws（ws-18443 路径）
  -> TUN wvtun0 (10.200.0.1/24)
  -> 目的网段过滤（仅允许 policy.routes）
  -> NAS 192.168.1.100 / 策略内网段
```

客户端 TUN IP 为 `10.200.0.2/24`，网关 TUN IP 为 `10.200.0.1/24`。客户端的路由、DNS 与 MTU 全部来自网关下发的隧道策略（当前策略为 `10.0.0.0/8` + `192.168.1.0/24`、`dns` 为空、MTU 1400）。网关对上行包按策略目的网段过滤，策略外的包直接丢弃。

客户端启动时会先登录 WebVPN、检查登录状态、通过 WebVPN 访问网关 `/wv/health`，再以 `client_id` 提交配对请求并等待 LuCI 批准，只有取得 token 后才建立隧道。

## 隧道策略

网关配置 `/etc/wvtun/gateway.json` 顶层新增 `policy` 对象：

```json
{
  "version": 1,
  "routes": ["10.0.0.0/8", "192.168.1.0/24"],
  "dns": [],
  "mtu": 1400
}
```

- `routes` 必填，至少一条 IPv4 CIDR；不允许 `0.0.0.0/0`（会接管全部流量并可能造成 WebVPN 回环），不允许重复网段。
- `dns` 可为空；元素必须是 IPv4 地址，不能是 `0.0.0.0` 或组播地址，不允许重复。
- `mtu` 范围 576–9000；`policy.mtu` 为 0 时继承顶层 `mtu`。
- `version` 在 LuCI 检测到策略内容变化时自增。
- 网关 `Normalized` 要求 `policy` 合法：缺少 `policy` 或 `routes` 为空时网关无法启动。

**下发**：客户端认证后调用 `GET /wv/config`，使用现有 HMAC 请求头（`X-GZ-Client` / `X-GZ-Ts` / `X-GZ-Nonce` / `X-GZ-Sign`，签名 URI 为 `/wv/config`），返回策略 JSON 和该已认证客户端的 `virtual_ip`（网关 v1.3.0 起）。每个连接准备阶段只拉取一次，**不轮询**；WebSocket 内部重连不会再次拉取。旧客户端可忽略 `virtual_ip` 字段。

**客户端行为**：

- `routes`、DNS、MTU 是路由器下发的隧道策略，客户端只保留“上次下发的策略”作为拉取失败时的兜底，并提示/记录沿用缓存。
- 如果从未收到过策略且拉取失败，客户端拒绝建立隧道；**不存在内置/本地静态回退路由**。成功拉取后覆盖缓存。
- Windows/Go 侧本地 JSON 不再接受 `routes`/`mtu`/`nas_ip`（旧文件会迁移/剥离这些字段，值被忽略），策略缓存在配置文件旁的 `<配置名>-policy.json`（如 `wvtun-policy.json`）。
- Android 本地隧道配置不再提供路由/MTU 编辑，策略缓存单独保存并显示版本/路由数/MTU；UI 文案为“隧道策略由路由器下发（尚未缓存，连接时获取）”/“隧道策略由路由器下发（上次缓存版本 vN，X 条路由，MTU Y）”。首次连接成功拉取后 UI 立即刷新。
- 连接时客户端用 `/wv/config` 返回的 `virtual_ip` 覆盖本地 TUN 地址（`virtual_ip` 本地字段只作旧版兼容占位）；Android、Windows GUI 与 LuCI 设备列表均只读展示路由器分配的地址，不在客户端编辑。

**网关侧强制过滤**：`internal/tunnel/server.go` 的 `webSocketReader` 在源 IP 校验后检查 `policy.AllowsDestination(dst)`；不在策略网段的上行包直接丢弃，WebSocket 不关闭，仅日志节流输出 `丢弃策略外上行包 client=... src=... dst=... count=N`。仅按目的网段过滤，不做端口过滤；源 IP 伪造校验保留。路由器侧与客户端下发同一份 policy，客户端路由仅决定“发不发进隧道”，服务端过滤决定“能否出隧道”。

**DNS 注意**：DNS 服务器必须落在策略的 `routes` 网段内，否则网关目的地址过滤会丢弃发往它的 DNS 请求；当前学校 WAN 的 `114.114.114.114`/`8.8.8.8` 不在已配置策略中且不能走隧道，因此当前 `dns` 留空。策略改动保存后网关会重启，已连接客户端要重新断开/连接以再次拉取新策略。

## 隧道协议

- 数据面只保留一条 WebSocket `GET /wv/ws`（`Upgrade: websocket`），旧的 `/wv/up`、`/wv/down` 及 HTTP 长轮询/流式协议已删除。
- 握手请求头包含 `X-GZ-Client`、`X-GZ-Ts`、`X-GZ-Nonce`、`X-GZ-Sign`；签名覆盖方法、URI、时间戳、随机数和空请求体。
- 每条二进制消息是 AES-256-GCM 加密的帧集合（密钥由 token 派生，nonce 前缀在密文中）；帧格式为 `uint16 len + IPv4 packet`，单条消息最多 256 包 / 128KiB。
- 保活：服务端每 25 秒 Ping，客户端每 25 秒 Ping，双方自动回复 Pong。
- 协议版本：`1`。

## 配置

### 网关配置 `/etc/wvtun/gateway.json`

```json
{
  "listen": "0.0.0.0:18443",
  "tun": "wvtun0",
  "tun_addr": "10.200.0.1/24",
  "mtu": 1400,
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

`policy` 为必填顶层字段，规则见上文“隧道策略”。

### 客户端配置 `wvtun-win11.json` / `wvtun.json`

```json
{
  "mode": "webvpn",
  "webvpn_base_url": "https://webvpn.gzist.edu.cn/",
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
- 配对时 WebVPN 用户名/密码可来自配置，也可在终端输入；配对成功后 Windows 客户端会把账号、密码和 token 写回配置文件（明文），以便下次自动登录。不想保存密码时，删除 `webvpn_password` 字段即可。
- 也可用环境变量 `WVTUN_WEBVPN_PASSWORD` 或配置字段 `webvpn_password_file` 提供密码。
- 出厂配置的 `token` 为空；首次使用必须完成配对。

## 配对流程

1. 客户端登录 WebVPN，检查 `GET /` 仍处于登录状态。
2. 通过 WebVPN 代理 URL 请求网关 `GET /wv/health`，确认网关可达且版本兼容。
3. 客户端生成随机 32 字节配对码，携带 `X-GZ-Pair-Code` 请求头调用 `GET /wv/pair/status?id=<client_id>` 提交/轮询配对；网关仅在 `/etc/wvtun/pending.json` 中记录配对码 SHA-256 哈希。已配对且持有有效 `token` 的客户端会先通过签名 `GET /wv/config` 校验令牌，不会重复领取。
4. 管理员在 LuCI 批准设备后，网关写入一次性 `pair_claim_hash`（5 分钟 TTL）；客户端首次以匹配配对码领取 `token` 后立即清除，后续无有效票据访问一律返回 HTTP `409`。
4. 管理员在 LuCI 批准后，网关分配虚拟 IP、生成 token、写入 `/etc/wvtun/gateway.json` 并重启；客户端轮询取回 token。
5. 客户端在连接准备阶段调用 `GET /wv/config` 拉取一次隧道策略与虚拟 IP（失败时仅可使用上次下发的策略缓存，无缓存则拒绝连接），随后通过 WebVPN 的 `ws-18443` 路径连接网关签名 WebSocket `/wv/ws` 建立隧道。网关 v1.2.0 起支持 `/wv/config`；v1.3.0 起同时返回已认证客户端的 `virtual_ip`，旧网关不返回该字段时沿用本地占位地址。

## 构建

环境变量：

```bash
export PATH=<toolchain-dir>/go/bin:$PATH
export GOPATH=<toolchain-dir>/gopath
export GOCACHE=<toolchain-dir>/gocache
export GOMODCACHE=<toolchain-dir>/gopath/pkg/mod
```

测试（最近一次 `go test ./...` 全通过）：

```bash
cd wvtunnel
go test ./...
go vet ./...
```

交叉编译：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o wvtun-gateway ./cmd/gateway
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o wvtun.exe ./cmd/wvtun
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags '-s -w' -o wvtun-gui.exe ./cmd/wvtungui
```

分发包：`dist/wvtunnel-win11-gui-v1.5.0.zip`（GUI）、`dist/wvtunnel-win11-v1.4.0.zip`（CLI）、`dist/wvtunnel-router-arm64-v1.3.0.tar.gz`（网关）。包内 `wintun.dll` 来自 Wintun 官方发布包。

三端 UI 统一按简洁风格：浅灰背景、白色卡片、海军蓝文字、橙色主按钮；Android 按多级页面重构，Windows GUI 为纯 Win32 自绘，LuCI 重排为同一视觉语言。Android 图标采用 CatMash 纯橘胖猫与自适应分层。

## 部署 OpenWrt 网关

路由器：OpenWrt 25.12.2，aarch64，地址 `192.168.1.1`。

1. 上传 `wvtun-gateway` 到 `/usr/bin/wvtun-gateway`，`gateway.json` 到 `/etc/wvtun/gateway.json`（0600）。升级时保留已有 `gateway.json`，并确认其已包含合法的 `policy`。
2. 安装 `/etc/init.d/wvtun` 并执行：

```sh
chmod 755 /usr/bin/wvtun-gateway /etc/init.d/wvtun
/etc/init.d/wvtun enable
/etc/init.d/wvtun restart
```

3. 防火墙：把 `wvtun0` 加入 lan zone，并开放 WAN TCP 18443：

```sh
uci set firewall.webvpn_tunnel=rule
uci set firewall.webvpn_tunnel.name='webvpn-tunnel'
uci set firewall.webvpn_tunnel.src='wan'
uci set firewall.webvpn_tunnel.proto='tcp'
uci set firewall.webvpn_tunnel.dest_port='18443'
uci set firewall.webvpn_tunnel.target='ACCEPT'
uci set firewall.webvpn_tunnel.family='ipv4'
uci add_list firewall.@zone[0].device='wvtun0'
uci commit firewall
/etc/init.d/firewall reload
```

4. 检查：

```sh
/etc/init.d/wvtun status
ip -4 addr show wvtun0
logread | grep wvtun-gateway
curl -s http://127.0.0.1:18443/wv/health
```

客户端配对前还会读取 `/etc/wvtun/pending.json` 中的待审批列表；需要同时部署 LuCI 管理页才能批准设备与维护隧道策略，分发包为 `dist/wvtunnel-luci-v1.2.0.tar.gz`。

## LuCI 管理页

源码位于 `openwrt/luci/`，分发包为 `dist/wvtunnel-luci-v1.2.0.tar.gz`。路由器上的文件位置：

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

页面地址：`/cgi-bin/luci/admin/services/wvtun`。页面在 CatMash 统一简洁风格下展示运行状态、待审批/已批准设备（含路由器分配的虚拟 IP）与“隧道策略”卡片，可编辑路由网段（每行一个 CIDR）、DNS 服务器（可留空，每行一个 IPv4）与 MTU。接口：

- `GET /data`：网关状态、已配对设备（不含明文令牌，仅返回 `has_token`）、待审批设备（不含 `pair_hash`）与当前策略。
- `POST /reveal`（带 LuCI CSRF token）：按需读取单台已配对设备的明文令牌（用于“显示令牌”/“复制令牌”）。
- `POST /approve`（带 LuCI CSRF token）：在 POSIX `fcntl` 锁保护下写 `/etc/wvtun/gateway.json`（含 5 分钟一次性 `pair_claim_hash`）并重启 `wvtun`，失败自动回滚。
- `POST /reject`（带 LuCI CSRF token）：删除待审批记录。
- `POST /remove`（带 LuCI CSRF token）：删除已配对设备（从 `/etc/wvtun/gateway.json` 移除）并重启 `wvtun` 使令牌立即失效；重启失败自动回滚。若清空最后一台设备，写回显式 `"clients":[]`，需搭配网关 v1.4.0+。
- `POST /policy`（带页面 CSRF token）：写入 `policy` 并重启 `wvtun`（前置拒绝 `0.0.0.0` 与组播 DNS，`gateway.json` 解析失败时拒绝覆盖返回 `config_corrupt`）；策略内容变化时 `version` 自增；保存或重启失败会回滚到保存前的完整配置。

待审批设备依赖网关的配对轮询修复：客户端请求 `/wv/pair/status` 时网关会写入 `pending.json`；只部署本 LuCI 包但使用旧网关时，页面不会出现新的待审批设备。

## 真实链路验证

隧道策略与网关过滤（2026-12-30，网关 v1.2.0 + Android v1.7.0 + Win11 客户端；虚拟 IP 在 v1.3.0 后由网关下发）：

```text
网关策略：10.0.0.0/8、192.168.1.0/24，dns=[]，mtu=1400
Android 日志：下发隧道策略 client=android-device01 version=1 routes=2 dns=0 mtu=1400
ip route get 10.0.1.10 -> dev tun0
ping 10.0.1.10: 2/2, rtt 21.989/32.105/42.221 ms（另一轮 3/3，28.204/37.342/48.803 ms）
UI：上次缓存版本 v1，2 条路由，MTU 1400
策略外：Win11 直连网关 WS 发送 192.0.2.1 Echo -> 丢弃
网关日志：丢弃策略外上行包 client=win11 src=10.200.0.2 dst=192.0.2.1 count=1
随后 192.168.1.100 Echo 正常回复，WS 连接未断开
LuCI 保存：HTTP 200 {"ok":true,"restarted":true,...}，网关重启后 running
测试：go test ./... 全通过；Android 82 项测试 0 失败 1 跳过；APK 已重建并安装
```

路由器日志：

```text
TUN wvtun0 就绪，地址 10.200.0.1/24，MTU 1400
gateway listening on 0.0.0.0:18443, tun=wvtun0
```

WebSocket 长连接稳定性（WebVPN `ws-` 路径，临时回显服务）：连续 30 分钟（1800 秒）0 错误、0 断线；59 次 ping 平均约 1 ms、最大 5 ms；30 次大包平均约 24 ms（1MiB 最大 107 ms）；空闲 300 秒后仍可收发。

Android 的 TUN fd 初始为非阻塞模式，客户端打开后已清除 `O_NONBLOCK`，避免上行读协程提前退出。

验证流程：

```text
登录 WebVPN → 检查登录状态 → GET /wv/health → 提交配对 → LuCI 批准
→ 启动 TUN → GET /wv/config 拉取策略 → WebSocket /wv/ws → 访问策略内地址
```

## WebVPN 登录

`internal/webvpn` 实现与扩展 `gzist_jw_plus` 对齐：

- AES-CFB-128，密钥/IV 均为 `wrdvpnisawesome!`。
- 登录失败后显示验证码，支持 `CAPTCHA_FAILED`、`TOO_MANY_ATTEMPTS`、`IP_FORBIDDEN`、`NEED_CONFIRM`。
- 验证码图片为 PNG 字节流，不使用 WebView。
- 登录后提供会话检查（`CheckSession`）与退出（`Logout`）；配对、策略和隧道请求复用同一 cookie jar。

## 已知问题与限制

- Win11 客户端的 Wintun/netsh 流程尚未在真实 Windows 上验证。
- Windows 客户端配对后会在配置文件中明文保存 WebVPN 密码；请保护 `wvtun.json`，或删除 `webvpn_password` 字段后每次启动手工输入。
- 网关低于 v1.3.0 时：v1.2.0 支持 `GET /wv/config`，但不会返回 `virtual_ip`；若客户端本地没有可用 TUN 地址则会失败。请升级到 v1.3.0 及以上，并搭配 Android v1.8.0、CLI v1.4.0、GUI v1.5.0、LuCI v1.2.0。
- 旧版客户端虽然仍可建立 WebSocket 隧道，但不会拉取策略；网关目的网段过滤仍然生效，建议全部升级。
- 更早的网关不支持 `/wv/ws` 或缺少 `/wv/health`，与当前客户端配对/隧道流程不兼容。
- 单 WebVPN 账号同时在线会触发 `NEED_CONFIRM`；多设备共享方案未实现。
- 仅支持 IPv4。
- 隧道只允许策略 `routes` 内的目的地址；仅按目的网段过滤，不做端口过滤。策略 `dns` 中的服务器也必须位于 `routes` 内，否则其 DNS 请求会被丢弃；当前 `dns` 留空。
- 网关监听在路由器 WAN，依赖 token 鉴权；token 泄露即需轮换。
- 强制关闭客户端窗口可能留下 `store=active` 路由，重启后清除。
- LuCI 删除已配对设备时若要删除最后一台，需要搭配网关 v1.4.0+（旧版网关校验要求至少 1 个客户端，删除会触发自动回滚并提示升级）。
