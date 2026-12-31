# CatMash · 广理 WebVPN 组网与客户端

> CatMash 是在广理 WebVPN 之上搭建的安全隧道：用一条 WebVPN 会话，让 Android、Windows 电脑与家中的 OpenWrt 路由器通过 WebSocket 隧道访问校园内网和 NAS。路由器批准设备、分配虚拟 IP，并统一下发路由、DNS 与 MTU。
>
> 完整步骤、拓扑与验证记录见 [`组网使用说明.md`](组网使用说明.md)，Go 网关及其协议细节见 [`wvtunnel/README.md`](wvtunnel/README.md)，统一界面规范见 [`docs/ui-design-system.md`](docs/ui-design-system.md)。仓库同时保留早期的 WebVPN 门户登录客户端。

## 应用一览

| 应用 | 当前版本 | 分发包 | 文档 |
| --- | --- | --- | --- |
| Android 组网客户端（CatMash） | v1.8.0 | [webvpn-tunnel-android-v1.8.0.apk](dist/webvpn-tunnel-android-v1.8.0.apk) | [组网使用说明](组网使用说明.md) · [工程说明](webvpn-android-tunnel/README.md) |
| Win11 组网客户端（GUI） | v1.5.0 | [wvtunnel-win11-gui-v1.5.0.zip](dist/wvtunnel-win11-gui-v1.5.0.zip) | [组网使用说明](组网使用说明.md) |
| Win11 组网客户端（CLI） | v1.4.0 | [wvtunnel-win11-v1.4.0.zip](dist/wvtunnel-win11-v1.4.0.zip) | [组网使用说明](组网使用说明.md) |
| OpenWrt 网关 | v1.4.0 | [wvtunnel-router-arm64-v1.4.0.tar.gz](dist/wvtunnel-router-arm64-v1.4.0.tar.gz) | [组网使用说明](组网使用说明.md) · [工程说明](wvtunnel/README.md) |
| 路由器 LuCI 管理页 | v1.3.0 | [wvtunnel-luci-v1.3.0.tar.gz](dist/wvtunnel-luci-v1.3.0.tar.gz) | [组网使用说明](组网使用说明.md) · [工程说明](wvtunnel/README.md) |
| WebVPN 门户客户端（早期） | 1.0.0 | [WebVPN-GZIST-1.0.0-debug.apk](dist/WebVPN-GZIST-1.0.0-debug.apk) | 本文件附录 |

> **协议与策略要求**：隧道数据面只保留签名 WebSocket（`/wv/ws`）。每个连接准备阶段调用一次 `GET /wv/config`，返回路由、DNS、MTU 和该认证设备的虚拟 IP（`virtual_ip`，网关 v1.3.0 起）；客户端不保留硬编码回退，只缓存上次下发策略与虚拟 IP。当前配套版本为 Android v1.8.0、Windows GUI v1.5.0、CLI v1.4.0、网关 v1.4.0、LuCI v1.3.0；Android/Windows GUI/LuCI 的虚拟 IP 均只读显示路由器分配值。设备首次连接需在 LuCI 批准，并可在 LuCI 中删除已配对设备。

## 组网界面截图

Android、LuCI 与 Windows GUI 采用同一套简洁视觉：暖白背景、白色卡片、海军蓝文字、橙色强调。以下截图来自真实平板和路由器（2026-12-30）：

| Android 已连接 | Android WebVPN 设置 | LuCI 控制台 |
| --- | --- | --- |
| ![Android 已连接](docs/screenshots/android-tunnel-connected.png) | ![Android WebVPN 设置](docs/screenshots/android-tunnel-webvpn.png) | ![LuCI 控制台](docs/screenshots/luci-desktop-new.png) |

Android 更多页面见 `docs/screenshots/android-tunnel-*.png`；Windows GUI 按相同规范重绘，真机运行截图待补充。

---

## 附录：WebVPN 门户客户端（早期版本）

面向 `https://webvpn.gzist.edu.cn` 的 Android 原生客户端，重点实现**登录**、**登录失败后的验证码输入与刷新**，以及登录成功后通过 WebView 访问 WebVPN 门户。界面按 `ui-ux-pro-max` 技能中的浅色 Claymorphism 风格设计。

> 当前版本 `1.0.0`（debug 签名，用于试用）。WebVPN 协议实现参考 `gzist_jw_plus` 扩展的 WebVPN 模块与 Wiki 文档。

## 下载与安装

- **APK**：[dist/WebVPN-GZIST-1.0.0-debug.apk](dist/WebVPN-GZIST-1.0.0-debug.apk)（9.7 MB）
- **SHA-256**：`bd886cfe803bf0a50a12774c7f47cef14de9f064372d10fd006425730aa48239`
- **包名**：`cn.edu.gzist.webvpn`
- **系统要求**：Android 8.0+（minSdk 26），targetSdk 35
- 安装方式：

```bash
adb install -r dist/WebVPN-GZIST-1.0.0-debug.apk
```

也可以把 APK 发送到手机，允许“安装未知应用”后点击安装。

## 界面截图

| 登录页 | 登录失败后（验证码出现） |
| --- | --- |
| ![登录页](docs/screenshots/login.png) | ![登录失败后的验证码界面](docs/screenshots/captcha.png) |

截图来自已连接 Android 17 测试设备（2272×3408）上的实际运行结果。

## 功能

- **账号登录**：学号/工号 + 密码，密码在本地使用 AES-CFB-128 加密后再提交，明文密码不落盘。
- **登录失败后显示验证码**：首次失败后自动显示验证码图片、验证码输入框与错误提示；支持“换一张”刷新。
- **验证码交互细节**：
  - `CAPTCHA_FAILED` 时清空验证码输入并自动聚焦；
  - `TOO_MANY_ATTEMPTS` / `IP_FORBIDDEN` 时给出 60 秒冷却倒计时；
  - 图片加载失败可点击重试；
  - 验证码图片为 PNG 字节流解码，不依赖 WebView；
- **异地登录确认**：服务端返回 `NEED_CONFIRM` 时弹出“账号已在其他设备登录”确认框，可选择“继续登录”（POST `/do-confirm-login`）或取消。
- **登录成功进入门户**：会话 Cookie 注入 WebView，打开服务端返回的门户 URL（限制同域 `webvpn.gzist.edu.cn` 并强制 HTTPS）。
- **门户操作**：顶部刷新、返回、退出登录；退出时清理 Cookie、WebStorage 与内存会话。
- **记住账号**：只保存 username（SharedPreferences），不保存密码。
- **登录帮助**：界面内说明验证码、账号锁定、二次验证等注意事项。
- **界面**：2200+ 行 Kotlin/Compose 代码，浅蓝/青色设计令牌、圆角卡片、状态标签、加载态、冷却态、错误提示和截图中的验证码界面；包含无障碍 `testTag` 与语义标签。

## 使用方法

1. 打开应用，输入学号/工号与密码，点击“登录”。
2. 若账号密码错误，界面会显示服务端提示（如“用户名或密码错误；还剩 4 次机会”），并在密码框下方出现验证码图片和输入框。
3. 输入图片中的验证码；看不清时点击“换一张”。验证码输入正确且账号密码无误后，验证码流程完成后即可登录门户。
4. 登录成功后进入 WebVPN 门户 WebView，可刷新页面或点击右上角退出。
5. 若服务端返回“账号已在其他设备登录”，在弹窗中选择“继续登录”即可踢掉旧会话。

> 本应用按需求实现**手动输入验证码**，不做自动 OCR/破解。`ALL IN/wiki/WebVPN验证码.md` 里的 OCR 服务是教务系统（JW）登录验证码的方案，不适用于 WebVPN 网关登录页。

## 协议解析

以下结论来自扩展源码 `gzist_jw_plus/lib/webvpn-crypto.js`、`webvpn-session.js`、真实登录页 HTML/JS 及线上实测。

### 1. 登录页

- 请求：`GET https://webvpn.gzist.edu.cn/login`
- 从 HTML 隐藏域解析：
  - `_csrf`（54 字符左右）
  - `captcha_id`（约 16 字符）
  - `needCaptcha`（页面初始为 `false`，服务端在失败后强制要求验证码）
- 登录失败后页面 JS 不会轮换这两个隐藏域，因此失败重试时继续使用同一 `captcha_id` 与 `_csrf`。

### 2. 密码加密

| 参数 | 值 |
| --- | --- |
| 算法 | AES-CFB-128（JCE: `AES/CFB/NoPadding`） |
| 密钥 | `wrdvpnisawesome!`（16 字节） |
| IV | `wrdvpnisawesome!`（与密钥相同） |
| 填充 | 无（CFB 流模式，密文长度 = UTF-8 明文长度） |
| 输出 | `hex(IV) + hex(ciphertext)` |

与扩展 `WebVpnCrypto.encryptPassword` 逐字节对齐。已验证向量：

| 明文 | 密文输出 |
| --- | --- |
| `Test@123` | `77726476706e6973617765736f6d6521d26dc874bb0adc79` |
| `密码Abc123!` | `77726476706e6973617765736f6d652163a73de75bbaaf28d3852a70c2` |
| `a`×16 | `77726476706e6973617765736f6d6521e769da619a5a8f2bd1d57922829dac31` |
| `x`×17 | `77726476706e6973617765736f6d6521fe70c37883439632c8cc603b9b84b52891` |

### 3. 登录请求

```http
POST /do-login
Content-Type: application/x-www-form-urlencoded
Referer: https://webvpn.gzist.edu.cn/login
X-Requested-With: XMLHttpRequest

_csrf=<csrf>&auth_type=local&username=<账号>&password=<AES 密文>&needCaptcha=false&captcha_id=<captcha_id>&captcha=<用户输入，可能为空>
```

### 4. 响应与错误码

响应为 JSON：`{ "success": false, "error": "...", "message": "...", "url": "...", "data": "...", "phone": "..." }`。

| `error` | 客户端处理 |
| --- | --- |
| `INVALID_ACCOUNT` | 显示错误消息，展示验证码区（首次失败后） |
| `CAPTCHA_FAILED` | 显示“验证码错误”，刷新验证码图片、清空并聚焦验证码输入框 |
| `TOO_MANY_ATTEMPTS` | 显示频率限制消息，展示验证码区，60 秒冷却 |
| `IP_FORBIDDEN` | 显示网络限制消息，展示验证码区，60 秒冷却 |
| `NEED_CONFIRM` | 弹出“账号已在其他设备登录”确认框；继续时 POST `/do-confirm-login` |
| `NEED_TWO_STEP` / `NEED_TWO_STEP_TOTP` | 提示当前版本不支持短信/动态口令二次验证 |
| `WECHAT_BINDING` | 提示需先在企业微信/网页端绑定 |
| `WEEK_PASSWORD_FORBID` | 显示弱密码提示 |
| `WEEK_PASSWORD_CHECK` | 显示服务端消息 |
| `INVALID_FAILURETIME` | 显示服务端消息 |
| 其他 | 显示 `message` / `url` / 默认“登录失败，请稍后重试” |

健康检查与错误处理细节：

- 服务端消息开头的本地化标签（如 `[local]:`）会在解析时移除，界面只显示可读中文消息；
- HTTP 非 2xx 转为 `WebVpnHttpException`，网络错误、超时、解析错误都会转为界面错误提示；
- 登录成功时保存 `username`（仅当勾选“记住账号”），清空密码和验证码，并返回 `url` 或 `data` 作为门户地址。

### 5. 验证码

- 获取：`GET /captcha/{captcha_id}.png?reload=<时间戳>`，请求带 `Referer: https://webvpn.gzist.edu.cn/login` 与浏览器 UA。
- 响应要求：`Content-Type` 以 `image/` 开头且字节数非空，首字节为 PNG 签名 `0x89`。
- 刷新“换一张”使用相同 `captcha_id`，只改变 `reload` 时间戳，服务端会返回新图片。
- 实测：相同 `captcha_id` 连续获取确实得到不同图片；验证码为 240×80 调色板 PNG（背景透明），在浅色卡片上可读。

### 6. 登录成功后的门户

- 服务端示例返回 `{"success": true, "url": "https://webvpn.gzist.edu.cn/"}`。
- 客户端将会话 Cookie 注入 WebView，打开该 URL；如果返回相对路径则基于 `https://webvpn.gzist.edu.cn/` 解析。
- 域名不在 `webvpn.gzist.edu.cn` 时回退到首页；`http` 自动升级为 `https`。

### 7. 已知协议/功能边界

- `NEED_TWO_STEP`、`NEED_TWO_STEP_TOTP`、`WECHAT_BINDING`：只提示，不实现二次验证或微信绑定。
- `WEEK_PASSWORD_CHECK`、`INVALID_FAILURETIME`：只显示消息，不实现页面跳转或 `/extend_failure_time` 请求。
- `NEED_CONFIRM` 流程仅在单元测试（MockWebServer）中覆盖，未用真实账号触发线上“踢下线”路径。
- 未实现 `ALL IN` 中的内网地址解析器（`AES-CFB` 目标主机编码与 `/http-{port}/` 代理 URL）和自定义内网地址入口；当前通过门户 WebView 访问资源。
- 真实成功登录（提供合法学号/密码后进入门户并加载页面）未做端到端验证，因为测试环境没有可用账号；失败→验证码路径已真实跑通。
- 未实现验证码自动识别（OCR）；按用户要求保留人工输入。

## 项目结构

```
webvpn-android/
├── app/src/main/java/cn/edu/gzist/webvpn/
│   ├── MainActivity.kt                 # 登录/门户切换、Edge-to-edge、系统栏
│   ├── data/
│   │   ├── WebVpnCrypto.kt             # AES-CFB 密码加密
│   │   ├── LoginPageParser.kt          # 从 HTML 解析 _csrf / captcha_id / needCaptcha
│   │   ├── LoginResponse.kt            # /do-login JSON 解析与 [local] 前缀清理
│   │   ├── InMemoryCookieJar.kt        # 会话 Cookie 保存、读取、快照
│   │   └── WebVpnClient.kt             # 登录页、登录、确认登录、验证码请求
│   ├── ui/
│   │   ├── LoginUiState.kt             # UI 状态
│   │   ├── LoginViewModel.kt           # 登录状态机、验证码加载、冷却、持久化
│   │   ├── LoginScreen.kt              # 登录界面与对话框
│   │   ├── PortalScreen.kt             # WebView 门户
│   │   └── theme/Theme.kt              # 设计令牌（颜色/字体/圆角）
│   └── ...
├── app/src/test/java/...               # 19 个单元测试（18 个默认执行 + 1 个可选真实联调）
├── app/src/test/resources/webvpn_login.html  # 真实登录页 HTML 夹具
├── app/build.gradle.kts                # AGP 8.8.0 / Kotlin 2.1.0 / Compose BOM 2024.12.01
├── gradle/wrapper/                     # Gradle 8.10.2（腾讯云镜像）
└── README.md
```

完整构建细节见 [webvpn-android/README.md](webvpn-android/README.md)。

## 测试与验证

### 单元测试

运行：

```bash
cd webvpn-android
./gradlew testDebugUnitTest
```

最近一次结果：**19 个测试，18 个执行全部通过，1 个可选真实联调测试跳过**（`LiveWebVpnTest`，需要显式启用）。覆盖：

- `WebVpnCryptoTest`（2）：空密码、扩展对齐的四组固定向量；
- `LoginPageParserTest`（4）：真实 HTML 夹具、属性引号变体、缺少 `_csrf` 抛错、缺少 `captcha_id` 容错；
- `LoginResponseParserTest`（6）：登录失败、`NEED_CONFIRM`、`url` 优先于 `data`、空白转 `null`、非法 JSON、`[local]:` 前缀清理；
- `WebVpnClientTest`（6，MockWebServer）：完整 `GET /login → POST /do-login → POST /do-confirm-login` 握手（加密密码、表单字段、Referer、Cookie 保持）、带 `reload` 的验证码字节流、验证码非图片/空 `captcha_id` 拒绝、HTTP 错误异常；
- `LiveWebVpnTest`（1，默认跳过）：真实网关 `GET /login`、验证码、`/do-login` 失败流程。

### 真实联调（失败→验证码）

通过 `WEBVPN_LIVE_TEST=1` 对 `webvpn.gzist.edu.cn` 实际请求，结果：

1. 首次失败（不存在账号）：返回 `INVALID_ACCOUNT`，消息为“用户名或密码错误；还剩4次机会”；
2. 验证码 PNG 能正常获取并解码，刷新后图片内容发生变化；
3. 失败后第二次请求携带空验证码：返回 `CAPTCHA_FAILED` / “验证码错误”（说明服务端在首次失败后强制校验验证码）；
4. 若两次请求间隔不足 1 秒，会触发 `TOO_MANY_ATTEMPTS`（“系统监测到您短时间点击多次登录，请稍后尝试登录”）；间隔 20 秒以上则正常返回验证码错误。

> 真实联调会消耗失败尝试次数并触发频率限制，日常开发请依赖单元测试；只有需要验证线上行为时才启用，并优先使用不存在的测试账号。

### 真机运行

在 Android 17（API 37）测试设备上通过 ADB 安装并启动：

- 安装成功，冷启动约 409 ms，当前焦点窗口为 `cn.edu.gzist.webvpn/.MainActivity`；
- 输入测试账号并提交一次，真实返回失败消息，验证码图片与输入框正确显示；
- 点击“换一张”后，验证码区域像素内容发生变化；
- 未出现 `FATAL EXCEPTION` / `AndroidRuntime` 崩溃。

## 构建

### 环境

- JDK 17
- Android SDK：Platform 35、Build-Tools 35.0.0、Platform-Tools
- Gradle Wrapper 8.10.2（已配置腾讯云镜像）
- AGP 8.8.0、Kotlin 2.1.0、Compose BOM 2024.12.01
- 依赖使用阿里云 Maven 镜像（`settings.gradle.kts`），便于国内网络构建

### 命令

```bash
cd webvpn-android
./gradlew assembleDebug testDebugUnitTest
# APK: app/build/outputs/apk/debug/app-debug.apk
```

若环境没有 `ANDROID_HOME`，请设置 `ANDROID_HOME`/`ANDROID_SDK_ROOT` 指向 SDK 目录；如使用自定义 JDK，请设置 `JAVA_HOME`。

### 可选真实联调测试

```bash
cd webvpn-android
WEBVPN_LIVE_TEST=1 ./gradlew testDebugUnitTest --tests '*LiveWebVpnTest*'
```

可选环境变量：

- `WEBVPN_TEST_USERNAME` / `WEBVPN_TEST_PASSWORD`：覆盖默认的不存在测试账号，用合法账号可进一步验证成功登录；
- `WEBVPN_LIVE_RETRY_DELAY_MS`：两次失败请求之间的等待毫秒数（建议 ≥ 20000，避免 `TOO_MANY_ATTEMPTS`）。

> 该测试会真实访问学校 WebVPN 网关，并消耗失败尝试次数/触发频率限制，请谨慎运行。

## 参考来源

- `gzist_jw_plus/lib/webvpn-crypto.js`
- `gzist_jw_plus/lib/webvpn-session.js`
- `gzist_jw_plus/tests/webvpn-session.test.js`
- `gzist_jw_plus/wiki/WebVPN*.md`
- 登录页真实 HTML（已保存为单元测试夹具 `webvpn-android/app/src/test/resources/webvpn_login.html`）
- UI 设计系统：`ui-ux-pro-max` 技能生成的 GZIST WebVPN design system 与 UX 规范

## 后续可做

- 用真实账号验证“登录成功 → 门户 WebView 加载 → 退出登录”的全链路；
- 补充二次验证（短信/动态口令）与企业微信绑定流程；
- 实现 `WEEK_PASSWORD_CHECK`、`INVALID_FAILURETIME` 对应的页面跳转/延长有效期的调用；
- 增加内网地址解析与直达入口（基于 `WebVPN接入.md` 的 `wrdvpnisthebest!` 目标编码与 `/http-{port}/` 代理 URL）；
- 设计正式发布签名与 release 构建配置。
