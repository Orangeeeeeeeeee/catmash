# WebVPN 组网增强功能调研与设计

## 1. 当前系统状态

### 1.1 架构
- 路由器 OpenWrt (`10.0.0.10`) 运行 `wvtun-gateway`，监听 `0.0.0.0:18443`，创建 `wvtun0` (10.200.0.1/24)。
- 客户端：Windows GUI/CLI、Android APK `webvpn-tunnel`。
- 传输：客户端通过 WebVPN 的 `ws-18443` 路径连接网关签名 WebSocket `/wv/ws`（AES-GCM 帧 + 25 秒心跳）；旧 `/wv/up`、`/wv/down` HTTP 协议已删除。
- 路由：网关 `gateway.json` 顶层 `policy` 配置路由网段、DNS 与 MTU，客户端连接准备阶段调用 `GET /wv/config` 拉取一次；当前策略为 `10.0.0.0/8` + `192.168.1.0/24`、`dns` 为空、MTU 1400。网关同时按策略目的网段过滤上行包。
- 配置：网关 `gateway.json` 含 `policy` 与静态客户端列表；客户端 `wvtun.json` 不再接受本地 `routes`/`mtu`/`nas_ip`，仅缓存上次下发的策略。

### 1.2 已完成
- WebVPN 登录 + 验证码输入（Android/Windows）。
- Android VpnService + TUN、Windows CLI/GUI。
- WebSocket-only 隧道数据面；Android v1.7.0 / CLI v1.3.0 / GUI v1.4.0 / 网关 v1.2.0 / LuCI v1.1.0 发布包。
- 客户端配对流程：登录 WebVPN → 检查登录状态/网关 → 提交配对 → LuCI 批准 → 自动获取 token/IP；配对轮询会写入 `pending.json`。
- 路由器下发隧道策略：网关 `GET /wv/config` 返回 `policy`（routes/DNS/MTU）；客户端每次连接准备只拉取一次、失败仅用上次缓存、无缓存拒绝连接；网关按目的网段丢弃策略外上行包（仅网段过滤，不做端口过滤）。
- LuCI 管理页面重做：客户端/待审批设备、批准/拒绝、一键复制 token、自动刷新、“隧道策略”卡片（保存写入 `gateway.json` 并重启网关，失败回滚）、浅色/深色与移动端适配。

## 2. 需要增加的功能

### 2.1 设备配对（Pairing）
**目标**：新设备无需手动编辑 JSON，管理员在 LuCI 一键同意，客户端自动获得配置。

现状：
- 客户端必须预先配置 `client_id` + `token` + `virtual_ip`。
- 新设备连接会被记录为 pending，但 token 需手动复制。

改进方案（分阶段）：
1. **阶段 1（已实现）**：pending + LuCI 手动 approve，返回 token，管理员复制到客户端。
2. **阶段 2（推荐）**：配对码（Pairing Code）
   - LuCI 生成 6 位配对码，有效期 5 分钟。
   - 客户端输入配对码，网关验证后自动下发 client_id/token/virtual_ip。
   - 客户端保存配置并自动连接。
3. **阶段 3**：二维码配对
   - LuCI 显示二维码，手机扫码完成配对（适合 APK）。

### 2.2 LuCI 界面增强
- 设备在线状态（最后活跃时间、当前连接）。
- 流量统计（上下行字节数、包数）。
- 路由/策略管理（网关统一下发 routes/DNS/MTU，已实现“隧道策略”卡片，可继续扩展为按客户端下发）。
- 令牌轮换/撤销。
- 日志查看（网关日志）。
- 一键重启网关。
- 深色/浅色主题适配（当前 LuCI 默认主题）。

### 2.3 客户端功能增强
- **自动配对**：输入配对码完成配置。
- **连接状态展示**：实时显示延迟、吞吐、重连次数。
- **自动重连**：网络切换后自动恢复。
- **多网关/故障转移**：支持多个网关地址。
- **选择性路由**：已改为由网关 `policy.routes` 统一下发（不再由客户端本地选择）；后续可考虑按设备下发不同策略。
- **DNS 配置**：网关 `policy.dns` 已支持下发给客户端（DNS 必须位于 `routes` 内，否则会被目的网段过滤丢弃；当前 `dns` 留空）。
- **通知**：连接/断开/错误通知。
- **日志导出**：便于排查。

### 2.4 安全与管理
- 令牌过期与轮换。
- 设备数量限制。
- IP 冲突检测。
- 审计日志（谁在何时连接/断开）。
- LuCI 二次确认危险操作。
- 防暴力破解（pending 频率限制）。

### 2.5 运维与更新
- 客户端自动更新检查。
- 网关版本显示与升级。
- 配置备份/恢复。
- 健康检查端点。

### 2.6 单 WebVPN 账号多设备共享（实测结论，2026-12-29）

- 同一会话 Cookie 在同一出口 IP 下同时打开 2 条 WebSocket 正常（本机实测）。
- 将同一 Cookie 交给不同出口 IP 的外部测试节点，请求 `/ws-18445/<加密目标>/` 时服务端返回 `302 /login?logoutByIpChange=true`，拒绝升级为 WebSocket；随后原出口 IP 用该 Cookie 新建 WebSocket 也被跳回登录页，会话失效。
- 结论：GZIST WebVPN 会话绑定登录来源 IP，不能把 Cookie 直接分发给不同网络的设备；跨网络的“一号多机”需采用单连接器/中转，或让所有设备共享同一出口 IP。
- ticket Cookie 为会话 Cookie（无 Max-Age/Expires，HttpOnly、Secure）；`show_vpn` 等辅助 Cookie 为 7 天。

## 3. 配对流程设计（阶段 2）

```
[LuCI] 生成配对码 ABC123 (5min)
        ↓
[客户端] 用户输入 ABC123
        ↓
[客户端] POST /pair/request {device_name, pairing_code}
        ↓
[网关] 验证配对码，生成 client_id/token/ip，写入 gateway.json，删除配对码
        ↓
[网关] 返回 {client_id, token, virtual_ip, gateway_info}
        ↓
[客户端] 保存配置，自动连接
```

需要新增网关端点：
- `POST /pair/start`（LuCI 调用，生成配对码）
- `POST /pair/claim`（客户端调用，领取配置）
- `GET /pair/status`（查询配对码状态）

## 4. LuCI 界面设计建议

遵循 ui-ux-pro-max 设计系统：
- 风格：Modern Dark Cinema（深色）。
- 主色：`#1E3A5F`，CTA：`#059669`。
- 卡片式布局，表格 + 操作按钮。
- 状态徽章（在线/离线/待审批）。
- 确认对话框（同意/拒绝）。
- Toast 提示操作结果。

## 5. 实施路线图

| 阶段 | 内容 | 状态 |
|---|---|---|
| P0 | LuCI 客户端管理 + pending 审批 + 隧道策略管理 | ✅ 已完成 |
| P1 | 配对码自动配对（网关 + 客户端） | 待开发 |
| P2 | 客户端状态/重连/统计 | 待开发 |
| P3 | 二维码配对 + 自动更新 | 待开发 |
| P4 | 安全审计 + 令牌轮换 | 待开发 |

## 6. 本次交付

- 路由器 LuCI：`/admin/services/wvtun` 可管理客户端与审批新设备。
- 网关：未知设备连接自动记录 pending。
- Android APK v1.7.0：展示路由器下发的隧道策略，本地不再编辑路由/MTU。
- Windows：GUI v1.4.0 / CLI v1.3.0，策略缓存在 `wvtun-policy.json`。
- 网关 v1.2.0：`GET /wv/config` 下发策略并执行目的网段过滤；LuCI v1.1.0 提供“隧道策略”卡片。
