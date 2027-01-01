# WebVPN 组网

通过学校的 WebVPN 把 Windows / Android 设备接入 OpenWrt 网关后的内网，再用 WebSocket 隧道访问策略允许的校内网段。数据面使用 AES-256-GCM 加密，隧道协议为 **v2**；控制面为明文 HTTP/WS，风险与部署缓解见下文。

> **版本与协议 v2**：客户端、网关必须同批升级；协议 v1 的旧客户端与旧网关不能与 v2 混用。

## 当前版本

| 组件 | 版本 | 分发包（`dist/`） |
| --- | --- | --- |
| Android 客户端 | v1.9.2 | [webvpn-tunnel-android-v1.9.2.apk](dist/webvpn-tunnel-android-v1.9.2.apk) |
| Windows GUI | v1.6.0 | [wvtunnel-win11-gui-v1.6.0.zip](dist/wvtunnel-win11-gui-v1.6.0.zip) |
| Windows CLI | v1.5.0 | [wvtunnel-win11-v1.5.0.zip](dist/wvtunnel-win11-v1.5.0.zip) |
| OpenWrt 网关 | v1.5.0 | [wvtunnel-router-arm64-v1.5.0.tar.gz](dist/wvtunnel-router-arm64-v1.5.0.tar.gz) |
| LuCI 管理页 | v1.4.0 | [wvtunnel-luci-v1.4.0.tar.gz](dist/wvtunnel-luci-v1.4.0.tar.gz) |

> Android 签名统一：`dist/` 中所有 Android APK 与 Gradle 直接构建的 APK 使用同一调试证书（SHA-256 `e17489acbea89b7e0a1e046d0929f4bb0b172e264beaa831b2d6438f4699b63c`）。此前安装旧 `8e05a02e...` 签名预览包的设备需先卸载一次；统一签名后的版本之间可直接覆盖升级。
>
> Android 默认网关：发布构建通过 `-PwvtunDefaultGatewayHost` 注入部署网关主机并作为首次安装的默认值；公开源码回退值仍为脱敏示例 `10.0.0.10`，真实地址不写入仓库。

分发包由发布流程生成在 `dist/`。该目录不随公开仓库分发，在公开仓库查看时上表相对链接不可用；请以本地发布产物或 Release 附件为准。部署步骤、配对流程、版本兼容与安全边界见 [组网使用说明.md](组网使用说明.md) 与 [wvtunnel/README.md](wvtunnel/README.md)。

## 仓库结构

- `wvtunnel/`：Go 网关、Windows CLI/GUI、隧道协议、OpenWrt 模板与 LuCI 管理页（当前版本见上表）。
- `webvpn-android-tunnel/`：Android 客户端 v1.9.2。
- `webvpn-android/`：早期仅登录 WebVPN 门户的旧客户端，已归档、不再分发，说明见其 [README](webvpn-android/README.md)。
- `docs/webvpn-enhancement-survey.md`：增强功能调研与现状快照（操作与安全边界以使用说明为准）。
- `docs/screenshots/`、`design/catmash/*.png`：不随仓库分发，文档不引用这些截图；`dist/` 不随仓库分发，分发包链接仅在本地产物存在时可用。

## 安全边界（必读）

- 网关默认只监听 `127.0.0.1:18443`，不默认开放 WAN；远程 WebVPN 反向代理直连须显式配置 `listen`、`allowed_peers` 和防火墙源地址限制。
- 网关只提供**明文 HTTP/WS**，不内置 TLS；WebVPN 的 HTTPS 只覆盖客户端到 WebVPN 这一段。反代到网关链路上的 `pairCode`、token、`pair_hint` 有泄露风险；优先本机反代、SSH 隧道或 TLS 终止。
- 帧序号 v2 用于防重放和检测乱序/丢帧，**不解决窃听**；数据面机密性由 AES-256-GCM 提供。
- Windows 客户端配对成功后会明文保存 WebVPN 密码（可删除字段改为手工输入）；Android 使用 Keystore 加密保存。详见各组件文档。

## 文档

- [组网使用说明.md](组网使用说明.md)：安装、配对、管理员操作、部署与故障处理。
- [wvtunnel/README.md](wvtunnel/README.md)：协议、配置、LuCI 接口、构建与已知限制。
- [webvpn-android-tunnel/README.md](webvpn-android-tunnel/README.md)：Android 构建与使用。

## 持续集成

`.github/workflows/ci.yml` 在 push / pull_request 上运行三组检查：Go 格式、vet、单测、`-race` 与 Windows/Linux 交叉编译；Android 单测与 debug APK 构建；LuCI Lua 加载、init 脚本语法、配置模板 JSON 与前端 JS 语法检查。工作流配置已做本地语法/命令级检查，但尚未在 GitHub Actions 上实际触发。
