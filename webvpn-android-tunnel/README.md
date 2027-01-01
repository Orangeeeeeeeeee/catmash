# CatMash · GZIST WebVPN 组网客户端（Android）

包名 `cn.edu.gzist.webvpntunnel`，当前版本 `1.9.2`（versionCode 11，debug 签名，用于试用），适用于 Android 8.0+（minSdk 26）。

本应用是 CatMash 三端统一方案中的 Android 客户端：先登录学校 WebVPN，再通过 OpenWrt 路由器上的 `wvtun-gateway`，以签名 WebSocket `/wv/ws` 建立本地 TUN（`VpnService`）。路由、DNS、MTU 与虚拟 IP 由路由器决定（连接准备阶段调用 `GET /wv/config` 拉取一次，返回 `virtual_ip`），本应用不内置静态回退，只保留“上次下发的策略与虚拟 IP”。长期运行时 WebVPN 会话过期（WebSocket 重连握手收到 3xx）后，v1.9.1 起会自动用当前登录信息重新登录并重建隧道；需要验证码/二次确认或重新登录失败时转入错误状态，需回前台处理。路由器网关部署与 Win11 客户端见 [`组网使用说明.md`](../组网使用说明.md)；界面规范见 [`docs/ui-design-system.md`](../docs/ui-design-system.md)；隧道协议与网关源码见 [`wvtunnel/README.md`](../wvtunnel/README.md)。

## 界面

CatMash 简洁风格（暖白背景、白色卡片、海军蓝文字、橙色强调），与 LuCI、Windows GUI 使用同一套视觉规范，适配平板竖横屏：

- **首页**：仅保留连接状态卡、连接信息与主操作；未连接时显示状态、策略版本与「连接 / 去登录 / 管理 WebVPN」，连接后显示虚拟 IP、网关、DNS、MTU、路由数量、策略版本和账户审批摘要。
- **设置**：分为「账户 / 网络 / 其他」——WebVPN 登录、自动登录；网关与设备、隧道策略；使用帮助、关于 CatMash。
- **WebVPN 登录**：账号、密码（可切换显示）、保存密码、自动登录、登录状态与「登录并申请审批」。验证码只在服务端要求时以弹窗出现，可刷新或更换图片。
- **网关与设备**：网关地址/端口、只读设备 ID、只读虚拟 IP（由路由器分配，不可修改）。
- **隧道策略**：只读展示版本、路由列表、DNS、MTU、路由数量和虚拟 IP；本机不再提供路由、DNS、MTU、虚拟 IP 编辑。

> 公开源码仓库不包含界面截图；以下为界面文字说明。

## 使用流程

1. 安装 `webvpn-tunnel-android-v1.9.2.apk`（本地发布产物或 Release 附件），打开应用。
2. 首页会随已保存的账号执行自动登录并检查审批（不会自动启动 VPN）。首次使用从首页进入「管理 WebVPN」→「WebVPN 登录」，填写账号与密码；「保存密码」「自动登录」可手动开关。服务端要求验证码时会弹窗，可点「换一张」。

> **网关主机默认值**：首次安装或清除应用数据时，网关主机使用发布构建注入的部署网关地址；未注入的源码构建回退为脱敏示例 `10.0.0.10`。升级不会覆盖已保存值，可在「管理 WebVPN」→「网关与设备」确认或修改。真实地址不写入仓库。

3. 点击「登录并申请审批」。客户端会登录 WebVPN、检查登录状态、检查路由器 `/wv/health`，再提交配对请求；设备 ID 为 `android-` 加 32 位小写十六进制（128 位随机数，持久保存），在「设置 → 网关与设备」中只读显示、可复制。旧版本短 ID 升级时会自动更换设备 ID，并清空旧 token、虚拟 IP 与待审批配对码，界面会提示需要重新配对。
4. 在路由器 LuCI 的 `服务 → WebVPN 组网`（`/cgi-bin/luci/admin/services/wvtun`）批准该设备。管理员可在同一页面维护路由网段、DNS 与 MTU。配对页会显示 8 位核对码（服务端 `pair_hint`，无 `pair_hint` 时由本机配对码 SHA-256 前 8 位推导），与路由器上显示的核对码一致后批准；配对码在重试、页面重建与进程重启后保持不变，取得 token 后自动清除。
5. 回到首页点击「连接」，在系统弹窗中允许 VPN（首次）。客户端会在连接前调用一次 `GET /wv/config`，获取路由器策略与已分配虚拟 IP，通过 `ws-18443` 路径连接 `/wv/ws`。若刚打开应用还未稳定，待首页状态就绪后再点连接。
6. 连接后访问策略 `routes` 内的地址，例如 `http://192.168.1.100:18080` 或校园内网 `10.0.1.10`（端口按实际服务修改）。

前置条件：

- 路由器已部署并运行 `wvtun-gateway` v1.5.0 或更新版本（`/etc/init.d/wvtun`），提供协议 v2 的 `/wv/health`、`/wv/ws` 与返回 `policy` + `virtual_ip` 的 `GET /wv/config`，且通过 WebVPN 可访问 `10.0.0.10:18443`。
- 配对请求通过 WebVPN 会话提交，不需要手机直接连接校园网；只要设备能访问学校 WebVPN 即可登录并等待审批。
- 配对通过后，策略修改会使网关重启；已连接客户端需断开重连才能再次拉取新策略与虚拟 IP。
- 协议 v2 与协议 v1 不兼容：本版 Android 只能搭配网关 v1.5.0，旧客户端与旧网关不能混用；请使用 Android v1.9.2、网关 v1.5.0、LuCI v1.4.0 并同批升级。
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
| `tunnel/TunnelVpnService.kt` | `VpnService`，按策略创建 TUN、路由、DNS 与 MTU；虚拟 IP 使用最新下发值或上次保存值，未分配则拒绝连接；WebVPN 会话过期后自动重新登录并重建隧道 |
| `tunnel/TunnelEngine.kt` | WebSocket 数据面：AES-GCM 帧编解码、批量发送、心跳、普通断线重连（不重复拉取策略）、TUN 读写；握手 3xx 识别为 WebVPN 会话过期并交由服务重新登录 |
| `tunnel/GatewaySigner.kt`、`tunnel/WebVpnGatewaySession.kt` | 请求签名、WebVPN 会话、登录状态、`/wv/health` 与 `/wv/pair/status` 配对/审批检查 |
| `data/` | WebVPN 登录页/响应解析、AES-CFB 与 AES-GCM 加密、验证码请求与响应、Cookie 保持 |

配置项（`TunnelConfig`）：`webvpnBaseUrl`、`username`、`password`、`captcha`、`gatewayHost`、`gatewayPort`、`clientID`、`token`、`virtualIP`。除验证码外，配置会持久化到 `tunnel_prefs`；密码与 token 用 Android Keystore AES-256-GCM 加密，验证码不保存。`virtualIP` 只保存最近一次路由器下发的地址，不是用户可编辑输入，空值表示尚未分配（界面显示“未分配”）；旧版本遗留的占位地址不会被当作有效分配。

路由、DNS、MTU 不在本地启动配置中，由网关下发；策略缓存（版本、路由、DNS、MTU，以及可选的 `virtual_ip`）单独保存。旧安装遗留的 `nas_ip`/`mtu`/`routes` 本地键会在加载/保存时清除，不会被当作策略或回退。

## 构建与测试

环境：JDK 17、Android SDK Platform 35 / Build-Tools 35.0.0、Gradle 8.10.2、AGP 8.8.0、Kotlin 2.1.0、Compose BOM 2024.12.01。

```bash
./gradlew testDebugUnitTest assembleDebug
# APK: app/build/outputs/apk/debug/app-debug.apk

# 本地发布构建：注入真实默认网关主机（真实值不写入仓库）
./gradlew testDebugUnitTest assembleDebug -PwvtunDefaultGatewayHost=<gateway-host>
```

仓库内的默认回退值是脱敏占位 `10.0.0.10`；不传 `-PwvtunDefaultGatewayHost` 时源码构建使用该占位。发布 APK 应通过构建参数注入部署环境的网关主机；本工作区随包发布的 APK 已按实际网关注入。

> 签名统一：`app/build/outputs/apk/debug/app-debug.apk` 就是分发用的 APK，统一使用标准 Android debug 证书（当前证书 SHA-256 `e17489acbea89b7e0a1e046d0929f4bb0b172e264beaa831b2d6438f4699b63c`），不要再用其他证书重签。其他构建机要复现同一签名时需复用同一把 debug keystore（不入库）。

最近一次结果：**154 项单元测试，153 项通过、1 项跳过、0 失败**（跳过项为需要显式启用的真实网关联调测试；`testDebugUnitTest assembleDebug` 构建成功）。测试覆盖 AES-CFB 固定向量、登录页隐藏域解析、登录响应解析、MockWebServer 下的 `/login → /do-login → /do-confirm-login` 握手、`TunnelSettingsStore` 的加密持久化/开关/原子写入/旧设备 ID 升级/待审批配对码语义、`TunnelViewModel` 的自动登录 pending 语义、`PairingRecoveryTest` 的异常恢复与取消重试语义、配对状态码分类（200/410/409/429/408/5xx/401）、配对退避与轮询决策（重试不换码）、128 位设备 ID 生成与校验、策略解析（DNS 必须在 routes 内、保留网段拒绝、版本 0 归一化为 1）、虚拟 IP 校验与只读展示、策略拉取的 401/429/5xx 分类、缓存兜底与“无缓存/无虚拟 IP 拒绝连接”语义，以及隧道帧 v2 序号、空批不发、下行来源/广播/组播过滤、WebSocket 握手 3xx（WebVPN 会话过期）与 401/429/网络错误分类及 `TunnelJobCoordinator` 换代竞态语义。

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

## v1.9.2 默认网关、v1.9.1 会话恢复与 v1.9.0 配对/数据面行为

- **默认网关主机（v1.9.2）**：`BuildConfig.DEFAULT_GATEWAY_HOST` 在构建时由 `-PwvtunDefaultGatewayHost=<gateway-host>` 注入；首次安装/清除数据时作为网关主机的初始值，已保存的配置不受升级影响。仓库默认回退值仍为脱敏示例 `10.0.0.10`；本工作区发布 APK 使用部署环境的实际网关主机，构建参数不写入仓库。
- **WebVPN 会话过期自动恢复（v1.9.1）**：长期运行后 WebSocket 重连握手收到 HTTP 3xx（WebVPN 反向代理重定向到登录页）时，`TunnelEngine` 抛出 `WebVpnSessionExpiredException`；`TunnelVpnService` 用当前配置重新登录 WebVPN、重新拉取策略、重建 TUN 并继续连接。连续 3xx 最多自动重建 2 次，超过后进入错误状态；会话稳定运行至少 5 分钟后重试计数清零。登录需要验证码/二次确认或失败时不会无限重试，状态显示错误，需要用户在应用内处理。
- **配对生命周期**：`pairCode` 在配对会话、自动重试、Activity 重建与进程重启内保持不变（Keystore 加密持久化），仅在成功领取 token 后清除；401/410/409/429/5xx/网络错误按类型处理，不再固定 60×2s 超时卡在 Loading。`pending / 410 pair_claim_expired / 409 pair_code_conflict` 继续轮询并提示（410 需管理员重新批准）；`409 already_paired / pair_code_conflict` 明确提示且不换码；`401` 与明确的永久失败才停止。成功、失败、取消都会复位 `approvalStatus`。
- **错误分类**：策略拉取、WebSocket 与配对中的 429/5xx/408/网络错误可重试；只有 401 视为设备失效（需要重新配对），429 不会被当作 Unauthorized。
- **策略校验**：DNS 必须落在 `routes` 内，拒绝保守保留网段（0/8、127/8、169.254/16、224/4、240/4 等，与 Go 网关一致），策略版本 0 归一化为 1；客户端收到非法策略拒绝应用。
- **帧序号 v2**：每个 WebSocket 二进制消息明文前加 8 字节大端 uint64 `seq`（每方向每连接独立，从 1 递增），整体 AES-GCM 加密；接收端校验 `seq == expected`，不匹配即断开重连；空批不发。下行包拒绝源地址为自身 VIP、拒绝广播/组播目标，限频日志并跳过无效包，不断会话。
- **服务与体验**：`TunnelVpnService` 用互斥 + 单线程 + generation 串行化 start/restart/stop/onDestroy，`droppedUplink` 改为会话级并在重连时重置；Android 13+ 启动前请求 `POST_NOTIFICATIONS`（拒绝时解释但可继续）；`persistNow`/`onStop` 等存储操作移到 `Dispatchers.IO`；验证码/登录失败后强制刷新登录页再取码。

## 真机验证

在 Android 17 测试平板（2272×3408，400 dpi，无线 ADB 地址 `<adb-device>:5555`）上：

- **v1.9.2（2027-01-01）**：使用 `-PwvtunDefaultGatewayHost` 注入部署网关主机后重新构建（versionCode 11，签名 `e17489ac...`）并安装到平板；清除应用数据后，在「设置 → 网络 → 网关与设备」确认网关主机默认值已等于注入的部署地址、端口 18443，版本页显示 1.9.2。源码不传该参数时仍回退到脱敏占位 `10.0.0.10`。本轮未重新登录 WebVPN/重新配对，连接流程沿用 v1.9.1 验证。
- **v1.9.1（2027-01-01，网关 v1.5.0 + LuCI v1.4.0）**：复现 v1.9.0 长期运行后 WebSocket 握手收到 HTTP 302 而界面仍显示“已连接”的问题；v1.9.1 将该握手结果识别为 WebVPN 会话过期。已在平板上确认：重装/强制停止后应用能用保存的 WebVPN 凭据自动登录并验证审批；连接后策略 v2、3 条路由、MTU 1400、虚拟 IP 不变，`ping` 与 NAS HTTP 200 正常。完整“运行到会话过期→收到 302→自动重新登录并恢复”的现场路径尚未重新等待整个过期周期实测，302/401/429/网络错误的分类由单元测试覆盖。
- **v1.9.0（2026-12-31，网关 v1.5.0 + LuCI v1.4.0）**：真实 WebVPN 与真实路由器联合验证通过。配对页显示 8 位核对码，管理员批准后自动领取 token；通知权限允许后连接成功，网关显示 `下发隧道策略 client=<device> virtual_ip=<vip> version=2 routes=3 dns=0 mtu=1400`。首页显示“已连接 / 在线 / 策略版本 v2”，只读展示虚拟 IP、3 条路由、MTU 1400 与账户审批摘要；`ip route get` 对 10/8 目标、`www.gzist.edu.cn` 所在网段和 NAS 均走 `tun0`；`ping 10/8 目标` 2/2，`ping www.gzist.edu.cn` 解析地址 2/2，NAS HTTP 200，`www.gzist.edu.cn` 经隧道返回 302。
- **v1.8.0（2026-12-30，网关 v1.3.0 + LuCI v1.2.0）**：连接成功；网关日志 `下发隧道策略 client=android-device01 virtual_ip=10.200.0.4 version=1 routes=2 dns=0 mtu=1400`。首页“已连接 / 在线 / 当前出口 10.0.0.10:18443”，连接信息显示虚拟 IP `10.200.0.4`、DNS `—`、MTU 1400、路由数量 2、策略版本 v1、账户审批已通过。`ip route get 10.0.1.10` 走 `tun0 table tun0 src 10.200.0.4`；`ping 10.0.1.10` 2/2（28.866/40.280/51.695 ms）；`ping 192.168.1.100` 2/2（19.884/24.491/29.098 ms）。
- **v1.8.0 UI**：首页只保留连接状态/连接信息与主操作；设置分「账户 / 网络 / 其他」；WebVPN 登录页可登录并申请审批，验证码以弹窗出现；网关与设备页设备 ID 与虚拟 IP 均为只读；隧道策略页只读展示下发值。94 项单元测试 0 失败、1 跳过。
- **v1.7.0 历史阶段（网关 v1.2.0）**：策略下发与网关过滤端到端验证通过——策略 `10.0.0.0/8` + `192.168.1.0/24`、`dns` 为空、MTU 1400；`ip route get 10.0.1.10` 走 `tun0`；`ping 10.0.1.10` 2/2（21.989/32.105/42.221 ms）；UI 显示“上次缓存版本 v1，2 条路由，MTU 1400”；82 项单元测试 0 失败、1 跳过。
- WebSocket-only 数据面端到端链路已验证：登录 WebVPN → 检查登录状态 → `/wv/health` → 配对 → 启动 TUN → `ping 192.168.1.100` 3/3 → `http://192.168.1.100:18080` 返回 HTTP 200；空闲 30 秒后仍可通。
- 历史版本已验证：登录升级后输入测试账号并保存密码，强制停止重开自动发起 WebVPN 登录且不自动启动 VPN；`tunnel_prefs.xml` 仅保存密文，无明文密码；关闭“保存密码”后密码 key 被删除、自动登录关闭；使用 `tc netem` 制造 8 秒延迟并旋转屏幕，Activity 重建后自动登录重试且不自动启动 VPN。
- 当前界面已在平板竖屏完成真实页面核对；验证码只在服务端要求时弹窗，弹窗可真实请求 `/captcha/{id}.png` 并刷新。
- 修复了 Android 上 TUN 文件描述符为非阻塞导致上行读线程无数据的问题（启动时显式清除非阻塞标志）。

## 已知限制

- 统一调试签名，仅用于试用：`dist/` 中所有 Android APK 与 Gradle 构建产物使用同一证书（SHA-256 `e17489acbea89b7e0a1e046d0929f4bb0b172e264beaa831b2d6438f4699b63c`）。此前安装过旧 `8e05a02e...` 签名预览包的设备需先卸载一次；统一签名后的版本之间可直接覆盖升级。正式分发前应改用受保护的发布密钥。
- 配置、密码和 token 会加密保存在本机（Android Keystore AES-256-GCM，`tunnel_prefs`）；默认开启保存密码和自动登录，可手动关闭；验证码不保存；关闭保存密码会删除密码密文并禁用自动登录。`allowBackup=false`，密文不进入系统备份。自动登录只登录并检查路由器审批，不自动启动 VPN；升级/换机后因 Keystore 密钥不可迁移，需要重新输入密码。
- 配对需要设备能访问学校 WebVPN，且路由器网关版本不低于 v1.5.0（协议 v2；`/wv/config` 返回 `policy` 与 `virtual_ip`）。协议 v1 的旧客户端/旧网关与本版不兼容，需同批升级。
- v1.9.2 在 v1.9.1 基础上把 Android 发布包的默认网关主机改为构建时注入的部署值（源码默认保持脱敏占位）；v1.9.1 增加了 WebVPN 会话过期的自动重新登录与 TUN 重建。协议 v2、pair_hint、配对重试、帧序号与策略下发已在真实设备、真实 WebVPN 和 v1.5.0 网关上联调通过；Windows 与 Linux 客户端仍未做真实 Windows 测试。
- 只支持 IPv4。路由、DNS、MTU 与虚拟 IP 完全由网关决定；客户端没有本地路由/虚拟 IP 编辑，也没有内置静态回退。从未拉取到策略或从未获得路由器分配的虚拟 IP 时拒绝建立隧道。
- 策略拉取失败但有缓存时，会提示并沿用上次下发的策略；成功拉取后覆盖缓存。
- 虚拟 IP 只由路由器分配并随 `/wv/config` 下发；本机仅缓存上次下发值用于展示/断网重连。首次配对或网络变化后若网关尚未分配，首页显示“未分配”且不能连接。
- DNS 服务器必须位于策略 `routes` 内，否则策略视为非法并被拒绝；保留网段（回环、链路本地、组播、保留、0/0）不能出现在 `routes` 中；当前学校环境 `dns` 留空。
- 单 WebVPN 账号多设备同时在线方案尚未实现。

## 相关文档

- [组网使用说明](../组网使用说明.md)
- [工作区总览](../README.md)
- [wvtunnel Go 网关/客户端工程](../wvtunnel/README.md)
