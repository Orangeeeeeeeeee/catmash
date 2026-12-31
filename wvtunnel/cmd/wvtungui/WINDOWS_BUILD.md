# Windows GUI 构建与权限说明

```powershell
# 1. 构建 CLI（带控制台，供 GUI 以独立控制台窗口调用以支持交互输入）
go build -o wvtun.exe ./cmd/wvtun

# 2. 构建 GUI（GUI 子系统，无控制台）
go build -ldflags="-H windowsgui -s -w" -o wvtun-gui.exe ./cmd/wvtungui

# 3. 可选：用 Windows SDK 的 mt.exe 将 wvtungui.manifest 嵌入 exe
mt.exe -manifest wvtungui.manifest -outputresource:wvtun-gui.exe;#1
```

- 未嵌入 manifest 时，程序仍会在运行时检测管理员令牌并弹出 UAC 提升询问；
  嵌入后额外获得 PerMonitorV2 DPI 感知与 Common Controls v6 主题。
- 运行目录需同时放置 `wvtun-gui.exe`、`wvtun.exe`、`wintun.dll` 与 `wvtun.json`。
- 启动 VPN 时，GUI 通过 `cmd /c start /wait wvtun.exe ...` 为配对/隧道子进程
  创建独立控制台窗口（stdin/stdout 为该控制台），因此验证码、NEED_CONFIRM、
  密码等交互输入不会读到 EOF；同时 `-logfile` 将同样的日志实时显示在 GUI 日志区。
- 非管理员启动时会提示是否以管理员身份重新启动（创建 TUN 需要管理员权限）。
- 界面“打开配置”按钮可打开 `wvtun.json`；文件缺失时会提示应放置的目录。
