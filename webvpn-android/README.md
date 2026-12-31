# GZIST WebVPN Android（开发说明）

> **已归档（2026-12-31）**：本目录仅保留历史代码与说明，不再分发 APK、不再维护，也不参与当前发布与测试矩阵。需要 WebVPN 组网请使用 [webvpn-android-tunnel](../webvpn-android-tunnel/README.md)（当前 v1.9.0，协议 v2）。下面的构建/测试说明仅适用于历史代码。

这是 `WebVPN组网` 工作区里的 Android 工程，包名 `cn.edu.gzist.webvpn`。功能说明、协议解析、测试结果和限制请先看上级目录的 [README.md](../README.md)。

## 环境要求

- JDK 17
- Android SDK：Platform 35、Build-Tools 35.0.0、Platform-Tools
- Gradle Wrapper 8.10.2（`gradlew` 会自动从腾讯云镜像下载）
- AGP 8.8.0、Kotlin 2.1.0、Compose BOM 2024.12.01

## 构建与测试

```bash
./gradlew testDebugUnitTest assembleDebug
```

产物：`app/build/outputs/apk/debug/app-debug.apk`。

真实网关联调测试默认跳过，显式启用：

```bash
WEBVPN_LIVE_TEST=1 ./gradlew testDebugUnitTest --tests '*LiveWebVpnTest*'
```

可选环境变量：`WEBVPN_TEST_USERNAME`、`WEBVPN_TEST_PASSWORD`、`WEBVPN_LIVE_RETRY_DELAY_MS`。该测试会消耗失败尝试次数，谨慎运行。

## 本工作区当前环境

本机工作区路径含空格/中文，并且沙箱只允许写工作区，因此构建工具链放在 `<toolchain-dir>`（重启后可能丢失，需要按需重装）。当前可用的构建命令：

```bash
env HOME=<toolchain-dir>/home \
    JAVA_HOME=<toolchain-dir>/jdk17/usr/lib/jvm/java-17-openjdk-amd64 \
    GRADLE_USER_HOME=<toolchain-dir>/gradle-user-home \
    LANG=C.UTF-8 LC_ALL=C.UTF-8 \
    ANDROID_HOME=<toolchain-dir>/sdk \
    ANDROID_SDK_ROOT=<toolchain-dir>/sdk \
    ./gradlew testDebugUnitTest assembleDebug
```

设备安装：

```bash
<toolchain-dir>/sdk/platform-tools/adb install -r app/build/outputs/apk/debug/app-debug.apk
```

## 模块速览

| 文件 | 作用 |
| --- | --- |
| `data/WebVpnCrypto.kt` | AES-CFB-128 密码加密，与扩展 `lib/webvpn-crypto.js` 对齐 |
| `data/LoginPageParser.kt` | 解析 `/login` 隐藏域：`_csrf`、`captcha_id`、`needCaptcha` |
| `data/LoginResponse.kt` | 解析 `/do-login` JSON，去掉消息中的 `[local]:` 标签 |
| `data/InMemoryCookieJar.kt` | 内存 Cookie 会话；登录后快照给 WebView |
| `data/WebVpnClient.kt` | 登录页、登录、确认登录、验证码图片请求 |
| `ui/LoginUiState.kt` | 登录页 UI 状态 |
| `ui/LoginViewModel.kt` | 登录状态机：校验、失败分支、验证码加载、冷却倒计时、记住账号、门户 URL 解析 |
| `ui/LoginScreen.kt` | Compose 登录界面、验证码区、确认弹窗、帮助弹窗 |
| `ui/PortalScreen.kt` | 登录成功后的 WebView 门户 |
| `ui/theme/Theme.kt` | 颜色、字体、形状设计令牌 |
| `MainActivity.kt` | 登录/门户页面切换与退出清理 |

## 测试

- `WebVpnCryptoTest`
- `LoginPageParserTest`（真实页面夹具 `app/src/test/resources/webvpn_login.html`）
- `LoginResponseParserTest`
- `WebVpnClientTest`（MockWebServer）
- `LiveWebVpnTest`（`WEBVPN_LIVE_TEST=1` 时启用）

## 已知限制

见上级 [README.md](../README.md) 的“已知协议/功能边界”一节。
