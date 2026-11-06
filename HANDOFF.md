# ClipRecorder 交接文档

最后一次更新：2026-11-02（1.4.4 之后）

给接手的人（或下一次会话）看的工作说明：项目怎么分层、状态存在哪、怎么打包、哪些地方是坑。面向用户的功能介绍见 `README.md`。

## 一句话

Windows 原生截图 / 录屏 / 框选翻译 / 局域网剪贴板同步工具。常驻托盘，Go + MyGo 原生 UI，无 WebView、无 FFmpeg。

## 技术栈

| 层 | 说明 |
| --- | --- |
| 语言 | Go 1.27+（`go.mod`），Windows only |
| UI | [MyGo](https://github.com/egoist/mygo) v0.5.5：原生窗口、GPU 玻璃面板、托盘、全局快捷键、剪贴板 |
| 捕获 | Win32 GDI `BitBlt`（`internal/capture`） |
| 编码 | Windows Media Foundation：H.264 硬件/软件编码，AAC 音频（`internal/recording`） |
| 翻译 | 本机 Windows OCR 取位置 + DeepSeek 视觉模型翻译（`internal/translation`） |
| 剪贴板同步 | 内置 HTTP 长轮询服务（`internal/clipsync`）+ Android App（`android/`） |
| 多语言 | `internal/i18n`，键为简体中文原文，缺条目回落中文 |

## 目录与关键文件

```
main_windows.go            应用生命周期、托盘菜单、快捷键注册、录屏悬浮条
selection_windows.go       选区窗口、截图/录屏参数面板、标注输入、复制流程
annotations_windows.go     画笔 / 模糊 / 序号 / 标记区域的模型与绘制
aspect_windows.go          录屏比例（9:16、16:9、3:4、4:3、1:1）
shot_card_windows.go       成品图圆角 + 投影 + 透明留白
shot_quality_windows.go    复制质量三档（低 / 中 / 高）
shot_clipboard_windows.go  直接走 Win32 写剪贴板（PNG + DIB，按需附文本）
selection_windows.go 内     shotDir / saveShot：截图落盘（Pictures\ClipRecorder，并在下载目录留同名副本）
sync_windows.go            剪贴板同步的托盘项、配对窗口（含二维码）
ime_windows.go             键盘空闲检测 + Ctrl+Space 切中英（托盘可关，默认关）
settings_windows.go        注册表读写小工具
startup_log_windows.go     启动日志（%APPDATA%\ClipRecorder\startup.log）
ui_windows.go              玻璃面板、按钮、徽标等共用控件
window_windows.go          置放窗口、DPI、录屏条定位
translation_windows.go     翻译覆盖层、Key 对话框、扫描光带
internal/clipsync/         同步服务端（Store + HTTP 长轮询 + 剪贴板读写）
internal/i18n/             语言目录（4 种语言）与持久化
internal/translation/      模型客户端、OCR、排版
android/                   ClipSync App（Kotlin，零第三方依赖除 zxing + appcompat）
```

## 构建与打包

```powershell
.\build.ps1                        # dist\ClipRecorder.exe（会先停掉本项目的实例）
.\build-installer.ps1              # dist\ClipRecorder-Setup.exe（内部会调 build.ps1）
.\build-apk.ps1                    # android 构建并把 APK 复制到 dist\ClipSync-debug.apk
```

- 版本号两处：`build-installer.ps1` 的 `$Version` 和 `.github/workflows/build.yml` 里的 tag 兜底值，改动要同步。
- Android 本地构建需要：JDK 17（`C:\Program Files\Java\jdk-17`）、Android SDK（`android\local.properties` 的 `sdk.dir`，用正斜杠）、Gradle 8.7（`target\tools\gradle-8.7`，脚本会自己找）。
- 不再用 Actions 构建 APK（`android.yml` 已删除）；Windows 安装包仍由 `build` workflow 在 push / `v*` tag 时构建，Release 只挂安装包，APK 需要手工 `gh release upload`。
- 交付习惯：本机 `dist\` 下的文件用本机文件链接发给用户（远端 Cindy 可直接右键下载），不要发 GitHub 链接。

## 状态存在哪里

注册表 `HKCU\Software\ClipRecorder`：

| 值 | 含义 |
| --- | --- |
| `AutoStart` | 开机启动（与 Run 键联动） |
| `Language` | 界面语言：`zh-Hans` / `zh-Hant` / `en` / `ja`，缺省跟随 Windows 显示语言 |
| `ImeIdleSwitch` | 6 秒无键盘输入切英文，默认 0 |
| `ClipSync` | 剪贴板同步开关，默认 0 |
| `ClipSyncToken` | 配对令牌（32 位 hex），首次开启时生成 |

文件：
- 截图：`%USERPROFILE%\Pictures\ClipRecorder\shot_*.png`，同时在 `%USERPROFILE%\Downloads` 留同名副本
- 录屏：`%USERPROFILE%\Videos\ClipRecorder\rec_*.mp4`（保存完成后路径自动进剪贴板）
- 翻译：`Downloads\translate_*.jpg` + `translate_*_zh.png`
- DeepSeek Key：`%APPDATA%\ClipRecorder\deepseek-key.dat`（DPAPI 加密）
- 启动日志：`%APPDATA%\ClipRecorder\startup.log`

## 剪贴板同步（局域网）

协议：`http://<PC>:47820`，令牌放 query `t=` 或头 `X-Token`。

```
GET  /api/ping                      → {"ok":true,"rev":n}
GET  /api/clip?since=<rev>          → 挂起最多 20 秒，有新内容立刻返回 {"rev","text"}
POST /api/clip {"text":"..."}       → 写入 PC 剪贴板，返回新 rev
```

- PC 端每 500ms 读 `GetClipboardSequenceNumber`，变了才读文本；哈希相同则不推（防回环）。
- 手机端：`android/` 的 `SyncService` 前台服务，长轮询 + 每秒比对手机剪贴板。
- 手机后台读写剪贴板需要一次性授权（重启手机不失效，卸载重装失效）：

```bash
adb shell appops set com.cliprecorder.sync READ_CLIPBOARD allow
adb shell appops set com.cliprecorder.sync WRITE_CLIPBOARD allow
```

- 手机 App **没有开机自启**，重启手机后要打开一次点「开始同步」。
- 已知限制：只同步纯文本；单设备；手机端要能访问 PC 的 LAN IP；首次连接需要 Windows 防火墙放行。

## 调试入口

- 启动失败：看 `%APPDATA%\ClipRecorder\startup.log`（每次启动截断重写，记录 start → lock → event loop → ready）。
- 需要看 stdout：`go build -o dist\diag\ClipRecorder-console.exe .`（不带 `-H windowsgui`）。
- Android 崩溃：`CrashLog` 把堆栈写进 App 私有 `last-crash.txt`，下次启动弹窗显示。
- 同步服务：`curl "http://127.0.0.1:47820/api/ping?t=<token>"`。

## 踩过的坑（别重复）

1. **预乘 alpha**：`image.RGBA` 是预乘格式，写半透明像素时必须同时缩放 RGB，否则 PNG 编码器反乘溢出，圆角上出现黑/彩色噪点。
2. **剪贴板 40 字节 INPUT**：`SendInput` 的 INPUT 在 x64 是 40 字节，且 scan code 必须用 `MapVirtualKey`，把虚拟键写进 scan code 会让 Ctrl+Space 变成字母 `wd`。
3. **多格式剪贴板**：同时放图片 + 文本 + 文件会让 WPS/Excel 粘成路径；默认只放图片，路径改成工具条勾选项。
4. **托盘菜单不能引用未创建的项**：菜单数组在 `syncMenuItem(a)` 之前读取 `a.syncItem` 会拿到 nil，MyGo 构建菜单时 panic，表现为"程序启动没反应"。
5. **Android 扫码**：`zxing-android-embedded` 的 POM 只声明 zxing core，但它引用 androidx.core/activity/fragment，必须自己加 `appcompat` 并开 `android.useAndroidX=true`，否则进扫码页 `NoClassDefFoundError`。
6. **手机后台剪贴板**：Android 10+ 默认只允许前台/输入法访问，普通 App 只能靠 appops（或 Shizuku）。
7. **crlf/line endings**：`.gitattributes` 强制 `*.go` 为 LF（否则 CI 的 gofmt 检查全红），`*.ps1/*.iss` 为 CRLF。
8. **gofmt 检查**：CI 会跑 `gofmt -l`，本地改完先 `gofmt -w`。
9. **安装包与运行实例**：`build.ps1` 会先杀掉本项目目录下的 ClipRecorder；静默安装会关旧实例、装完自动启动。

## 测试

```powershell
go vet ./...
go test ./...
$env:CLIPRECORDER_CLIPBOARD_TEST=1; go test . -run TestCopyShotToClipboard   # 会改写真实剪贴板
```

UI 用 `ui.NewTester` 做无窗口渲染测试（示例见 `i18n_ui_test.go`、`annotations_windows_test.go`）。

## 近期变更（本次会话）

- 截图标注四件套：画笔（5px 大红，二次曲线平滑）、模糊（强度 75、圆角裁剪，拖动时显示亮黄色虚线框，参数同标记区域）、序号（12px 红底白字，按墨迹居中，位数自适应）、标记区域（3px 红色圆角虚线，自绘 8px 线段 + 5px 间隔，可多个）。
- 成品图：圆角 + 投影 + 透明留白，DIB 副本按白色压平（修掉旧软件黑底）；可在工具条关闭。
- 复制质量三档；「复制路径」勾选项（默认关）；下载目录同名副本。
- 录屏：选区内整体拖动、完成自动复制路径、悬浮条避开录制区域（远程可见）、硬编/软编徽标、比例行。
- 翻译：覆盖层 2px 边框、失焦也能 Esc 关闭、空闲不在时 ESC 有效。
- 多语言：托盘 + 所有面板/弹窗/通知，4 种语言，缺省跟随系统。
- 剪贴板同步：PC 服务 + 二维码配对 + Android App（扫码、前后台双向同步）。
- 输入法：6 秒空闲切英文（默认关，托盘可开），用托盘 OCR 判断中/英，模拟 Ctrl+Space。

## 待办 / 可以继续做

- 剪贴板同步：图片/文件、多设备、手机开机自启、断线重连优化、「重置配对令牌」入口。
- 翻译：内部错误详情（`internal/recording` 等）尚未接入多语言。
- 录屏：鼠标指针录制、录制中切换声音设备。
