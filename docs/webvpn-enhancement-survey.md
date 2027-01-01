# WebVPN 组网增强功能调研与设计（现状快照）

> **适用范围**：本文是架构与增强方向的现状快照，当前操作与安全边界以 [组网使用说明](../组网使用说明.md)、[wvtunnel/README.md](../wvtunnel/README.md) 为准。文中 `10.0.0.10`、`10.200.0.1/24`、`10.0.0.0/8`、`192.168.1.0/24` 等均为脱敏示例，部署时替换为真实 WebVPN 入口、路由器 LAN/WAN、TUN 网段、策略路由和 DNS；真实值只写入部署环境，不回填仓库。
>
> **版本基线**：Android v1.9.2、Windows GUI v1.6.0、Windows CLI v1.5.0、OpenWrt 网关 v1.5.0、LuCI v1.4.0，隧道协议 **v2**。旧协议 v1 客户端/网关不兼容，须同批升级。

## 1. 当前系统状态

### 1.1 架构

- 路由器 OpenWrt（示例 `10.0.0.10`）运行 `wvtun-gateway`，默认监听 `127.0.0.1:18443`，创建 `wvtun0`（示例 `10.200.0.1/24`）。远程 WebVPN 反向代理直连须显式修改 `listen` 并配置 `allowed_peers` 与防火墙源限制；控制面仍是明文 HTTP/WS，没有内置 TLS，反代链路存在 `pairCode`/token/`pair_hint` 泄露风险，优先本机反代、SSH 隧道或 TLS 终止。详见 [使用说明第 7 节](../组网使用说明.md)。
- 客户端：Windows GUI v1.6.0 / CLI v1.5.0、Android v1.9.2。Windows 客户端配对成功后明文保存 WebVPN 密码（可删除该字段，启动时手工输入）；Android 使用 Keystore 加密保存；默认网关主机在发布构建时注入，公开源码保持脱敏占位。Android v1.9.1 起在 WebSocket 握手收到 3xx 时会重新登录 WebVPN、重新拉取策略并重建隧道。
- 传输：客户端通过 WebVPN 的 `ws-18443` 路径连接网关签名 WebSocket `/wv/ws`。数据面为 AES-256-GCM，25 秒 Ping/Pong；协议 v2 每条二进制消息在加密前带 8 字节大端帧序号，接收端严格校验 `seq == expected`，用于防重放和乱序/丢帧检测，**不解决窃听**。旧 `/wv/up`、`/wv/down` HTTP 协议已删除。
- 路由与策略：`gateway.json` 顶层 `policy` 配置 `routes`/`dns`/`mtu`，客户端在连接准备阶段调用一次 `GET /wv/config` 拉取；`dns` 必须位于 `routes` 内，当前 `dns` 留空。网关只按目的网段过滤上行包，不做端口过滤；`routes` 拒绝 `0.0.0.0/0`、重复网段和保留网段。客户端只缓存上次下发的策略，无缓存且拉取失败就拒绝建立隧道。
- 配置：`gateway.json` 含 `policy`、`pending_file` 与已配对 `clients`；客户端 `wvtun.json` 不再接受本地 `routes`/`mtu`/`nas_ip`，策略缓存为 `<配置名>-policy.json`。`gateway.json`、`pending.json` 权限 `0600`，网关与 LuCI 使用 POSIX 文件锁，加锁失败 fail-closed。
- 配对：客户端生成随机 32 字节配对码（64 位十六进制），`pair_hint` 为 `SHA-256(pairCode)` 前 8 位。配对码在一次配对会话（重试、Activity 重建、进程重启）内稳定；LuCI 待审批卡片显示 8 位核对码，批准时必须输入。批准后 5 分钟内可幂等领取，成功不删除 claim；过期返回 `410`，由 LuCI「重新批准」恢复，不删除设备；`409 already_paired` / `409 pair_code_conflict` 均不换码。客户端对 `429`/408/5xx/网络错误退避重试，只有 `/wv/config` 返回 `401` 才停止并重新认证；重放表按客户端分桶，单客户端超限只返回 `429`。

### 1.2 已完成（当前版本）

- WebVPN 登录 + 验证码输入（Android/Windows），Android `VpnService` + TUN、Windows CLI/GUI。
- WebSocket-only 隧道数据面、AES-256-GCM 加密帧与协议 v2 帧序号、重放表（每客户端 1024、全局 8192、TTL 约 10 分钟）、`429`/`401` 分类处理。
- 配对生命周期：pending 写入 `pending.json`、LuCI 核对码批准、5 分钟幂等领取、过期 `410` 后「重新批准」、陈旧/过期 pending 拒绝批准、`0600` 与文件锁。
- 路由器下发隧道策略与网关目的网段过滤；客户端策略缓存、无缓存拒绝连接。
- LuCI 管理页面：待审批/已批准设备、核对码输入批准、重新批准/拒绝/删除/显示令牌、策略卡片（保存后重启、失败回滚）、自动刷新、浅色卡片与移动端适配。
- Android 使用 Keystore AES-256-GCM 保存配置、密码和 token，`allowBackup=false`，配对码配对期间加密保存、成功后清除；Android 13+ 在启动 VPN 前请求通知权限，不阻塞连接。

## 2. 增强方向（未实现或待改进）

### 2.1 设备配对

新设备已无需手工编辑 JSON：客户端生成配对码，管理员在 LuCI 输入 8 位核对码批准后自动获得 token/虚拟 IP。后续可增加：

- 二维码配对（LuCI 展示、手机扫码），或客户端扫码带入 WebVPN/网关参数。
- 管理员侧批量审批/一键复制授权信息、配对审计记录。
- 多设备并发配对与冲突的可视化提示（当前靠 `409` 状态码与页面待审批列表）。

> **历史方案说明**：早期设计曾考虑“LuCI 生成 6 位配对码，客户端输入后由网关直接下发配置”。该方案未采用；当前实现与文档均以“客户端生成配对码 + LuCI 输入 8 位核对码批准”为准。

### 2.2 LuCI 界面增强

- 设备在线状态（最后活跃时间、当前连接数）。
- 流量统计（上下行字节数、包数）。
- 按客户端下发不同策略（当前为全网关统一策略）。
- 令牌轮换/撤销（当前仅删除设备使 token 失效）。
- 网关日志查看。
- 更细的待审批设备定位与批量操作。

### 2.3 客户端功能增强

- **连接状态**：延迟、吞吐、重连次数统计。
- **自动重连**：网络切换后的恢复策略。（当前配对/拉取失败有退避重试，重连策略可继续完善。）
- **多网关/故障转移**。
- **通知**：连接/断开/错误通知（当前 Android 已请求通知权限，Windows 通知能力待完善）。
- **日志导出**：便于排查。
- 按设备策略、二维码配对后的自动配置等与配对功能相关的能力。

### 2.4 安全与管理

- 令牌过期与轮换。
- 设备数量限制。
- IP 冲突检测。
- 审计日志（谁在何时连接/断开）。
- 防暴力破解（当前已有 pending 限流与批准校验，可继续细化全局配额与告警）。
- 控制面 TLS 或 mTLS（当前依赖回环监听、`allowed_peers`、防火墙源限制、SSH 隧道/本机反代/TLS 终止等部署缓解；不要把明文 HTTP 描述为安全连接）。

### 2.5 运维与更新

- 客户端自动更新检查。
- 网关版本显示与升级提示。
- 配置备份/恢复。
- 健康检查扩展（当前 `/wv/health` 仅返回 `{"ok":true}`，监控不要依赖旧字段）。

### 2.6 单 WebVPN 账号多设备共享（历史实测结论，2026-12-29）

- 同一会话 Cookie 在同一出口 IP 下同时打开 2 条 WebSocket 正常（当时环境实测）。
- 将同一 Cookie 交给不同出口 IP 的测试节点，请求 `/ws-18445/<加密目标>/` 时服务端返回 `302 /login?logoutByIpChange=true`，拒绝升级为 WebSocket；随后原出口 IP 用该 Cookie 新建 WebSocket 也被跳回登录页，会话失效。
- 结论：WebVPN 会话绑定登录来源 IP，不能把 Cookie 直接分发给不同网络的设备；跨网络的“一号多机”需采用单连接器/中转，或让所有设备共享同一出口 IP。当前一个 WebVPN 账号仍建议只运行一个客户端连接器。
- ticket Cookie 为会话 Cookie（无 Max-Age/Expires，HttpOnly、Secure）；`show_vpn` 等辅助 Cookie 为 7 天。

## 3. 配对流程（当前实现）

```text
[客户端] 生成随机 pairCode，计算 pair_hint = SHA-256(pairCode) 前 8 位
   ↓  GET /wv/pair/status?id=<client_id>（X-GZ-Pair-Code）
[网关] 记录 pending（pair_hash 哈希），返回 200 approved:false + pair_hint
   ↓  LuCI「待审批设备」显示设备 ID、来源地址、8 位核对码
[管理员] 核对设备并在批准弹窗输入 8 位核对码
   ↓  POST /wv/approve（校验新鲜度、哈希、核对码、VIP）
[网关] 分配虚拟 IP、生成 token、写入 gateway.json 与 5 分钟 claim，重启
   ↓  客户端用同一 pairCode 重新轮询
[网关] 200 approved:true（token、virtual_ip），claim 保留；过期返回 410
   ↓
[客户端] 保存配置；GET /wv/config 拉取策略；连接 /wv/ws
```

相关端点与状态码（`/wv/pair/status` 仅 GET，必须有 `X-GZ-Pair-Code`）：

- `200 approved:false`：等待批准，返回 `pair_hint`。
- `200 approved:true`：批准后 5 分钟内（含重试、响应丢失、网关重启），同一配对码幂等领取；不删除 claim。
- `410 pair_claim_expired`：超过 5 分钟未领取，保留 claim；管理员在 LuCI 点「重新批准」延后 5 分钟并重启，不删除设备。
- `409 pair_code_conflict`：同一设备 ID 已被另一配对码占用（pending 尚未过期）；不换码，等旧条目过期或管理员拒绝旧记录后重试。
- `409 already_paired`：设备已配对但配对码不匹配/无有效 claim；不泄露期望的核对码，需重新批准或删除设备。
- `429`：限速，按 `Retry-After` 退避重试；重复 nonce 为 `401`。

## 4. 界面设计说明

- 当前 Android、Windows GUI、LuCI 统一采用浅色简洁风格：浅灰背景、白色卡片、海军蓝文字、橙色主按钮；LuCI 为单列/卡片布局，窄屏可用。
- 早期讨论的 LuCI 深色主题（深色/电影感）未采用，本文不再作为实施依据。

## 5. 路线图

| 阶段 | 内容 | 状态 |
|---|---|---|
| P0 | LuCI 客户端管理 + pending 审批 + 隧道策略管理 | 已完成 |
| P1 | 配对生命周期：核对码批准、5 分钟幂等领取、过期重新批准、协议 v2 防重放 | 已完成（Android v1.9.0、GUI v1.6.0、CLI v1.5.0、网关 v1.5.0、LuCI v1.4.0） |
| P2 | 客户端状态/重连/流量统计 | 部分完成（重试退避与状态提示已实现，统计待补充） |
| P3 | 二维码配对 + 自动更新 | 待开发 |
| P4 | 安全审计 + 令牌轮换 + 控制面 TLS | 待开发 |

## 6. 当前交付基线

- `dist/` 不随公开仓库分发；以下分发包链接仅在本地发布产物存在时可用。
- Android：[webvpn-tunnel-android-v1.9.2.apk](../dist/webvpn-tunnel-android-v1.9.2.apk)（versionCode 11）；使用说明见 [webvpn-android-tunnel/README.md](../webvpn-android-tunnel/README.md)。
- Windows GUI：[wvtunnel-win11-gui-v1.6.0.zip](../dist/wvtunnel-win11-gui-v1.6.0.zip)；CLI：[wvtunnel-win11-v1.5.0.zip](../dist/wvtunnel-win11-v1.5.0.zip)。
- 网关：[wvtunnel-router-arm64-v1.5.0.tar.gz](../dist/wvtunnel-router-arm64-v1.5.0.tar.gz)；LuCI：[wvtunnel-luci-v1.4.0.tar.gz](../dist/wvtunnel-luci-v1.4.0.tar.gz)。
- 协议 v2，客户端与网关必须同批升级；旧版不兼容。真实路由器与 Android 的 v2 端到端验证已完成，Windows 实机验证仍待完成。
