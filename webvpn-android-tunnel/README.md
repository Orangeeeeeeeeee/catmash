# CatMash · GZIST WebVPN 组网客户端（Android）

包名 `cn.edu.gzist.webvpntunnel`，当前版本 `1.8.0`（versionCode 8，debug 签名，用于试用），适用于 Android 8.0+（minSdk 26）。

本应用是 CatMash 三端统一方案中的 Android 客户端：先登录学校 WebVPN，再通过 OpenWrt 路由器上的 `wvtun-gateway`，以签名 WebSocket `/wv/ws` 建立本地 TUN（`VpnService`）。路由、DNS、MTU 与虚拟 IP 由路由器决定（连接准备阶段调用 `GET /wv/config` 拉取一次，返回 `virtual_ip`），本应用不内置静态回退，只保留“上次下发的策略与虚拟 IP”。路由器网关部署与 Win11 客户端见 [`组网使用说明.md`](../组网使用说明.md)；界面规范见 [`docs/ui-design-system.md`](../docs/ui-design-system.md)；隧道协议与网关源码见 [`wvtunnel/README.md`](../wvtunnel/README.md)。

## 界面

CatMash 简洁风格（暖白背景、白色卡片、海军蓝文字、橙色强调），与 LuCI、Windows GUI 使用同一套视觉规范，适配平板竖横屏：

- **首页**：仅保留连接状态卡、连接信息与主操作；未连接时显示状态、策略版本与「连接 / 去登录 / 管理 WebVPN」，连接后显示虚拟 IP、网关、DNS、MTU、路由数量、策略版本和账户审批摘要。
- **设置**：分为「账户 / 网络 / 其他」——WebVPN 登录、自动登录；网关与设备、隧道策略；使用帮助、关于 CatMash。
- **WebVPN 登录**：账号、密码（可切换显示）、保存密码、自动登录、登录状态与「登录并申请审批」。验证码只在服务端要求时以弹窗出现，可刷新或更换图片。
- **网关与设备**：网关地址/端口、只读设备 ID、只读虚拟 IP（由路由器分配，不可修改）。
- **隧道策略**：只读展示版本、路由列表、DNS、MTU、路由数量和虚拟 IP；本机不再提供路由、DNS、MTU、虚拟 IP 编辑。

| 首页（未连接） | 已连接 | 设置 |
| --- | --- | --- |
| ![首页](../docs/screenshots/android-tunnel-home.png) | ![已连接](../docs/screenshots/android-tunnel-connected.png) | ![设置](../docs/screenshots/android-tunnel-settings.png) |
| **WebVPN 登录** | **网关与设备** | **隧道策略** |
| ![WebVPN 登录](../docs/screenshots/android-tunnel-webvpn.png) | ![网关与设备](../docs/screenshots/android-tunnel-gateway.png) | ![隧道策略](../docs/screenshots/android-tunnel-policy.png) |

## 使用流程

1. 安装 [`dist/webvpn-tunnel-android-v1.8.0.apk`](../dist/webvpn-tunnel-android-v1.8.0.apk)，打开应用。
2. 首页会随已保存的账号执行自动登录并检查审批（不会自动启动 VPN）。首次使用从首页进入「管理 WebVPN」→「WebVPN 登录」，填写账号与密码；「保存密码」「自动登录」可手动开关。服务端要求验证码时会弹窗，可点「换一张」。
3. 点击「登录并申请审批」。客户端会登录 WebVPN、检查登录状态、检查路由器 `/wv/health`，再提交配对请求；设备 ID（`android-xxxxxxxx`）在「设置 → 网关与设备」中只读显示、可复制。
4. 在路由器 LuCI 的 `服务 → WebVPN 组网`（`/cgi-bin/luci/admin/services/wvtun`）批准该设备。管理员可在同一页面维护路由网段、DNS 与 MTU。
5. 回到首页点击「连接」，在系统弹窗中允许 VPN（首次）。客户端会在连接前调用一次 `GET /wv/config`，获取路由器策略与已分配虚拟 IP，通过 `ws-18443` 路径连接 `/wv/ws`。若刚打开应用还未稳定，待首页状态就绪后再点连接。
6. 连接后访问策略 `routes` 内的地址，例如 `http://192.168.1.100:18080` 或校园内网 `10.0.1.10`（端口按实际服务修改）。

前置条件：

- 路由器已部署并运行 `wvtun-gateway` v1.3.0 或更新版本（`/etc/init.d/wvtun`），提供 `/wv/health`、`/wv/ws` 与返回 `policy` + `virtual_ip` 的 `GET /wv/config`，且通过 WebVPN 可访问 `10.0.0.10:18443`。
- 配对请求通过 WebVPN 会话提交，不需要手机直接连接校园网；只要设备能访问学校 WebVPN 即可登录并等待审批。
- 配对通过后，策略修改会使网关重启；已连接客户端需断开重连才能再次拉取新策略与虚拟 IP。
- 不支持策略下发的旧版客户端仍可建立 WebSocket，但不会拉取策略；网关的目的网段过滤仍然生效。请使用 Android v1.8.0、网关 v1.3.0、LuCI v1.2.0。
- 同一 WebVPN 账号不要同时运行多个客户端；单 WebVPN 账号多设备共享方案仍在计划中。

## 工程结构

| 文件 | 作用 |
| --- | --- |
| `app/src/main/java/cn/edu/gzist/webvpntunnel/MainActivity.kt` | 入口、加密设置持久化、VPN 授权、设备 ID、启动/停止服务、策略与虚拟 IP 状态 |
| `data/TunnelSettingsStore.kt` | Keystore AES-GCM 加密保存配置/密码/token、原子写入、自动登录判定；策略缓存单独 key 保存 |
| `data/TunnelPolicyCache.kt` | 上次下发策略（含可选 `virtual_ip`）的读写；缓存缺失或损坏时不发明默认值；可单独保存上次下发的虚拟 IP |
| `ui/TunnelViewModel.kt` | 在 Activity 级保存自动登录 pending 状态，支持旋转取消后重试 |
| `ui/TunnelScreen.kt` | 首页、设置分组、WebVPN 登录与验证码弹窗、网关与设备、只读策略、帮助、关于 |
| `ui/theme/TunnelTheme.kt` | 简洁设计令牌（暖白背景、白色卡片、海军蓝文字、橙色强调、字号与形状） |
| `tunnel/TunnelConfig.kt` | 本地启动配置（WebVPN 账号/密码/网关/设备 ID/token/最近虚拟 IP；不含路由/DNS/MTU）与虚拟 IP 校验/展示辅助函数 |
| `tunnel/TunnelPolicy.kt` | 路由器下发的策略模型（version/routes/dns/mtu/可选 virtual_ip）与校验 |
| `tunnel/TunnelPolicyClient.kt` | 使用签名请求头调用 `GET /wv/config` 拉取策略 |
| `tunnel/TunnelPreparer.kt` | WebVPN 登录、拉取策略（每次连接准备只拉一次）、解析并保存路由器下发的虚拟 IP、构造网关 WebSocket URL（`ws-<端口>/<加密主机>/wv/ws`） |
| `tunnel/TunnelVpnService.kt` | `VpnService`，按策略创建 TUN、路由、DNS 与 MTU；虚拟 IP 使用最新下发值或上次保存值，未分配则拒绝连接 |
| `tunnel/TunnelEngine.kt` | WebSocket 数据面：AES-GCM 帧编解码、批量发送、心跳、断线重连（不再重复拉取策略）、TUN 读写 |
| `tunnel/GatewaySigner.kt`、`tunnel/WebVpnGatewaySession.kt` | 请求签名、WebVPN 会话、登录状态、`/wv/health` 与 `/wv/pair/status` 配对/审批检查 |
| `data/` | WebVPN 登录页/响应解析、AES-CFB 与 AES-GCM 加密、验证码请求与响应、Cookie 保持 |

配置项（`TunnelConfig`）：`webvpnBaseUrl`、`username`、`password`、`captcha`、`gatewayHost`、`gatewayPort`、`clientID`、`token`、`virtualIP`。除验证码外，配置会持久化到 `tunnel_prefs`；密码与 token 用 Android Keystore AES-256-GCM 加密，验证码不保存。`virtualIP` 只保存最近一次路由器下发的地址，不是用户可编辑输入，空值表示尚未分配（界面显示“未分配”）；旧版本遗留的占位地址不会被当作有效分配。

路由、DNS、MTU 不在本地启动配置中，由网关下发；策略缓存（版本、路由、DNS、MTU，以及可选的 `virtual_ip`）单独保存。旧安装遗留的 `nas_ip`/`mtu`/`routes` 本地键会在加载/保存时清除，不会被当作策略或回退。

## 构建与测试

环境：JDK 17、Android SDK Platform 35 / Build-Tools 35.0.0、Gradle 8.10.2、AGP 8.8.0、Kotlin 2.1.0、Compose BOM 2024.12.01。

```bash
./gradlew testDebugUnitTest assembleDebug
# APK: app/build/outputs/apk/debug/app-debug.apk
```

最近一次结果：**94 项单元测试，93 项通过、1 项跳过、0 失败**（跳过项为需要显式启用的真实网关联调测试；`testDebugUnitTest assembleDebug` 构建成功）。测试覆盖 AES-CFB 固定向量、登录页隐藏域解析、登录响应解析、MockWebServer 下的 `/login → /do-login → /do-confirm-login` 握手、`TunnelSettingsStore` 的加密持久化/开关/原子写入语义、`TunnelViewModel` 的自动登录 pending 语义、`PairingRecoveryTest` 的异常恢复与取消重试语义，以及隧道策略解析、虚拟 IP 校验与只读展示、签名拉取、缓存兜底与“无缓存/无虚拟 IP 拒绝连接”语义。

本工作区当前工具链在 `<toolchain-dir>`（路径含空格/中文的工作区无法直接作为 SDK 安装目录）：

```bash
env HOME=<toolchain-dir>/home \
    JAVA_HOME=<toolchain-dir>/jdk17/usr/lib/jvm/java-17-openjdk-amd64 \
    GRADLE_USER_HOME=<toolchain-dir>/gradle-user-home \
    LANG=C.UTF-8 LC_ALL=C.UTF-8 \
    ANDROID_HOME=<toolchain-dir>/sdk \
    ANDROID_SDK_ROOT=<toolchain-dir>/sdk \
    <toolchain-dir>/gradle-8.10.2/bin/gradle --no-daemon testDebugUnitTest assembleDebug
```

安装到设备：

```bash
<toolchain-dir>/sdk/platform-tools/adb install -r app/build/outputs/apk/debug/app-debug.apk
```

## 真机验证

在 Android 17 测试平板（2272×3408，400 dpi，无线 ADB 地址 `<adb-device>:5555`）上：

- **v1.8.0（2026-12-30，网关 v1.3.0 + LuCI v1.2.0）**：连接成功；网关日志 `下发隧道策略 client=android-device01 virtual_ip=10.200.0.4 version=1 routes=2 dns=0 mtu=1400`。首页“已连接 / 在线 / 当前出口 10.0.0.10:18443”，连接信息显示虚拟 IP `10.200.0.4`、DNS `—`、MTU 1400、路由数量 2、策略版本 v1、账户审批已通过。`ip route get 10.0.1.10` 走 `tun0 table tun0 src 10.200.0.4`；`ping 10.0.1.10` 2/2（28.866/40.280/51.695 ms）；`ping 192.168.1.100` 2/2（19.884/24.491/29.098 ms）。
- **v1.8.0 UI**：首页只保留连接状态/连接信息与主操作；设置分「账户 / 网络 / 其他」；WebVPN 登录页可登录并申请审批，验证码以弹窗出现；网关与设备页设备 ID 与虚拟 IP 均为只读；隧道策略页只读展示下发值。94 项单元测试 0 失败、1 跳过。
- **v1.7.0 历史阶段（网关 v1.2.0）**：策略下发与网关过滤端到端验证通过——策略 `10.0.0.0/8` + `192.168.1.0/24`、`dns` 为空、MTU 1400；`ip route get 10.0.1.10` 走 `tun0`；`ping 10.0.1.10` 2/2（21.989/32.105/42.221 ms）；UI 显示“上次缓存版本 v1，2 条路由，MTU 1400”；82 项单元测试 0 失败、1 跳过。
- WebSocket-only 数据面端到端链路已验证：登录 WebVPN → 检查登录状态 → `/wv/health` → 配对 → 启动 TUN → `ping 192.168.1.100` 3/3 → `http://192.168.1.100:18080` 返回 HTTP 200；空闲 30 秒后仍可通。
- 历史版本已验证：登录升级后输入测试账号并保存密码，强制停止重开自动发起 WebVPN 登录且不自动启动 VPN；`tunnel_prefs.xml` 仅保存密文，无明文密码；关闭“保存密码”后密码 key 被删除、自动登录关闭；使用 `tc netem` 制造 8 秒延迟并旋转屏幕，Activity 重建后自动登录重试且不自动启动 VPN。
- 当前界面已按平板竖屏截取真实页面（`docs/screenshots/android-tunnel-*.png`）；验证码只在服务端要求时弹窗，弹窗可真实请求 `/captcha/{id}.png` 并刷新。
- 修复了 Android 上 TUN 文件描述符为非阻塞导致上行读线程无数据的问题（启动时显式清除非阻塞标志）。

## 已知限制

- debug 签名，仅用于试用。
- 配置、密码和 token 会加密保存在本机（Android Keystore AES-256-GCM，`tunnel_prefs`）；默认开启保存密码和自动登录，可手动关闭；验证码不保存；关闭保存密码会删除密码密文并禁用自动登录。`allowBackup=false`，密文不进入系统备份。自动登录只登录并检查路由器审批，不自动启动 VPN；升级/换机后因 Keystore 密钥不可迁移，需要重新输入密码。
- 配对需要设备能访问学校 WebVPN，且路由器网关版本不低于 v1.3.0（`/wv/config` 返回 `virtual_ip`；v1.2.0 只能下发策略）。旧版客户端不再拉取策略，建议升级到 Android v1.8.0。
- 只支持 IPv4。路由、DNS、MTU 与虚拟 IP 完全由网关决定；客户端没有本地路由/虚拟 IP 编辑，也没有内置静态回退。从未拉取到策略或从未获得路由器分配的虚拟 IP 时拒绝建立隧道。
- 策略拉取失败但有缓存时，会提示并沿用上次下发的策略；成功拉取后覆盖缓存。
- 虚拟 IP 只由路由器分配并随 `/wv/config` 下发；本机仅缓存上次下发值用于展示/断网重连。首次配对或网络变化后若网关尚未分配，首页显示“未分配”且不能连接。
- DNS 服务器必须位于策略 `routes` 内才会生效；当前学校环境 `dns` 留空。
- 单 WebVPN 账号多设备同时在线方案尚未实现。

## 相关文档

- [组网使用说明](../组网使用说明.md)
- [工作区总览](../README.md)
- [wvtunnel Go 网关/客户端工程](../wvtunnel/README.md)
