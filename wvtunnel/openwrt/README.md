# OpenWrt / LuCI 部署说明（WebVPN 组网）

本目录包含 OpenWrt 网关服务、LuCI 管理界面与部署模板。版本：LuCI **1.4.0**，网关 `wvtun-gateway` **1.5.0**。

## 文件布局

```
wvtunnel/openwrt/
├── etc/
│   ├── init.d/wvtun          # procd 启动脚本（可执行）
│   └── wvtun/
│       ├── gateway.json      # 网关配置模板（默认仅监听回环）
│       └── pending.json      # 待审批设备列表（初始空数组）
└── luci/
    ├── controller/wvtun.lua  # LuCI 控制器
    ├── view/wvtun/overview.htm
    └── static/wvtun/         # CSS / JS
```

安装到路由器时建议路径：

- `/etc/init.d/wvtun`
- `/etc/wvtun/gateway.json`
- `/etc/wvtun/pending.json`
- `/usr/lib/lua/luci/controller/wvtun.lua`
- `/usr/lib/lua/luci/view/wvtun/overview.htm`
- `/www/luci-static/resources/wvtun/wvtun.css`
- `/www/luci-static/resources/wvtun/wvtun.js`

## 依赖

- `kmod-tun`（TUN 设备）
- `iptables` 或 `nftables`（NAT / 转发；脚本默认尝试 iptables）
- `luci-base`、`luci-compat`（LuCI）
- `/usr/bin/wvtun-gateway`（网关二进制，需自行放置/打包）
- `nixio`（LuCI 锁；不可用时 LuCI 写操作会 fail-closed 拒绝）

## 安装与启用

```sh
chmod 0755 /etc/init.d/wvtun
chmod 0600 /etc/wvtun/gateway.json /etc/wvtun/pending.json
/etc/init.d/wvtun enable
/etc/init.d/wvtun restart
```

LuCI 页面：**服务 → WebVPN 组网**（`/cgi-bin/luci/admin/services/wvtun`）。

## 真实地址替换（脱敏占位）

仓库内所有地址均为占位，部署时必须替换：

- `<gateway_host>`：路由器/网关对外地址（仅文档/反代配置使用，不要写入仓库）。
- `<webvpn_proxy_ip>`：WebVPN 反向代理的真实出站 IP。
- `192.0.2.x` / `10.x`：示例网段，按实际内网替换。
- `gateway.json` 中的 `tun_addr`、`policy.routes`、`policy.dns` 按实际网络调整。

## 默认安全

- `gateway.json` 默认 `listen` 为 `127.0.0.1:18443`，**不监听 WAN**。
- init 脚本**不会**开放 WAN 18443，也不会添加放行全网的防火墙规则。
- 默认不提供内置 TLS；仅建议在可信 LAN 或通过受信反向代理访问。

## 远程 WebVPN 反向代理直连（可选）

若必须让远程 WebVPN 反代直接连接网关：

1. 修改 `/etc/wvtun/gateway.json` 的 `listen` 为真实监听地址（例如 `0.0.0.0:18443` 或反代可达地址），并重启服务。
2. 在 WAN 防火墙中**只允许**真实 WebVPN 反向代理源地址 `<webvpn_proxy_ip>` 访问 18443，拒绝其它来源。
3. 明确：当前网关为明文 HTTP，公网暴露存在风险；仅在源地址严格限制或上层 TLS 终止时使用。

示例（iptables，真实地址请替换）：

```sh
iptables -I INPUT -p tcp --dport 18443 -s <webvpn_proxy_ip> -j ACCEPT
iptables -A INPUT -p tcp --dport 18443 -j DROP
```

## init 脚本行为

- procd 管理：`USE_PROCD=1`，`respawn` 自动拉起，stderr/stdout 记录日志。
- 启动前校验 `gateway.json` 可读且基本合法，检查 TUN 设备节点与内核模块。
- 开启 `net.ipv4.ip_forward=1`。
- 可选为配置的 `tun_addr` 子网添加 MASQUERADE（iptables 可用时）。
- 进程名 `wvtun-gateway`，可通过 `pidof wvtun-gateway` 检测。

## LuCI 功能要点

- 待审批设备显示 `pair_hint`（8 位核对码）而非完整 `pair_hash`。
- 批准时必须输入并校验 8 位核对码；后端校验 `pair_hash` 为 64 位十六进制、`last_seen` 不超过 30 秒、`first_seen` 不超过 600 秒，否则拒绝且不修改/重启。
- 已批准设备显示 claim 状态与过期时间；过期 claim 可“重新批准”（保留 hash，重置过期时间并重启，不删除设备）。
- 策略校验：DNS 必须落在 routes 内；拒绝保留网段；虚拟 IP 必须属于 `tun_addr` 子网且非网络/广播地址。
- 文件锁 fail-closed：nixio 不可用或加锁失败时拒绝写入。

## 静态检查

```sh
sh -n wvtunnel/openwrt/etc/init.d/wvtun
python3 -m json.tool wvtunnel/openwrt/etc/wvtun/gateway.json
python3 -m json.tool wvtunnel/openwrt/etc/wvtun/pending.json
```
