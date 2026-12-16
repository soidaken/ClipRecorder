# ClipRecorder

[![build](https://github.com/soidaken/ClipRecorder/actions/workflows/build.yml/badge.svg)](https://github.com/soidaken/ClipRecorder/actions/workflows/build.yml)

**简体中文** · [English](README.en.md) · [日本語](README.ja.md)

Windows 原生截图 / 录屏 / 框选翻译 / OCR / 取色工具，常驻系统托盘。用 Go 编写，界面由 [MyGo](https://github.com/egoist/mygo) 直接绘制（GPU 原生 UI），无 WebView、无 HTML/JS，也不依赖 FFmpeg 即可录屏。

## 核心能力

- **截图**：拖动框选或单击吸附窗口；选区支持拖边调整、整体拖动、方向键微调，带像素放大镜。工具条提供标注、撤销/重做、钉图、另存为与复制。
- **录屏**：先框选区域，再在选区下方紧凑工具条里设置系统声音、麦克风、帧率、画质、比例和可选 GIF（本机有 FFmpeg 时显示），默认自动优先硬件编码并用「硬编 / 软编」标出；录制条只保留计时与停止。
- **文字识别**：框选文字区域，松开后用本地 PP-OCR 识别并复制，原位弹出「识别成功，已复制」轻提示。
- **框选翻译**：框选文字区域，松开后自动识别语言并原位替换译文（按住鼠标查看原文，`Esc` 或右键关闭）；工具条提供复制原文、复制译文与另存为。
- **屏幕取色**：带 11×11 像素放大镜，支持 `Tab` 切换 HEX / RGB / HSL，方向键 1px（`Shift` 10px）微调，单击或 `Enter` 复制并弹出轻提示。
- **统一完成反馈**：截图、录屏、GIF 完成后统一在屏幕右下角弹出结果浮卡（缩略图 + 钉图/另存为/复制文件/复制路径/在文件夹中显示），不再擅自覆盖剪贴板或强行弹开资源管理器。
- **托盘与设置**：单击托盘打开带图标的快捷面板；右键打开精简菜单；开机启动、语言、截图/录屏默认参数、DeepSeek Key 统一收进跟随系统深浅色的 Windows 11 风格设置窗口。

## 快捷键

| 快捷键 | 功能 |
| --- | --- |
| `Ctrl+I` | 框选截图（选区后：`Enter`/`Ctrl+C` 复制、`Ctrl+P` 钉图、`Ctrl+S` 另存为、`Ctrl+Z`/`Ctrl+Y` 撤销重做、方向键/`Shift` 微调） |
| `Ctrl+R` | 框选录屏（先选区域，再在下方工具条点「开始录制」或按 `Enter`） |
| `F1` / `F2` | 录制中暂停 / 继续（仅录制期间生效） |
| `Ctrl+Shift+T` | 停止录制并保存 |
| `Ctrl+B` | 框选文字，本地 PP-OCR 识别并复制 |
| `Ctrl+T` | 框选文字区域，自动翻译并原位覆盖显示 |
| `Ctrl+Q` | 屏幕取色（放大镜，`Tab` 切格式，方向键微调，单击/`Enter` 复制） |
| `Alt+Space` | 应用启动器 |
| `Esc` / 右键 | 取消框选 / 关闭浮层 |

## 截图标注与输出

工具条全部使用 Fluent UI System Icons（常规线性 / 选中填充）：

- **标记区域**、**箭头**、**画笔**、**文字**、**序号标记**、**模糊**（拖完立即生效，可 `Ctrl+Z` 撤销）、**聚光**。
- **颜色**：单个颜色按钮，展开 8 个预设色与自定义拾色器；文字描边自动按明度匹配黑/白反差色。
- **更多选项（`⋯`）**：图片质量（低 / 中 / 高）、样式（原图 / 浅色卡片 / 深色卡片）与「同时复制文件路径」开关，修改后自动记住为下次默认值。
- **保存路径**：自动保存默认开启，截图存于 `%USERPROFILE%\Pictures\ClipRecorder\`（不再往下载目录写重复副本），录屏存于 `%USERPROFILE%\Videos\ClipRecorder\`。

## 技术栈

| 环节 | 实现 |
| --- | --- |
| 语言 / UI | Go 1.27+ + MyGo v0.5.5：原生窗口、Mica/玻璃材质、托盘、全局快捷键、Fluent Icons |
| 屏幕捕获 | Win32 GDI `BitBlt` |
| 视频编码 | Windows Media Foundation，H.264 / MP4，硬件编码自动探测与软件回退 |
| 音频 | WASAPI（`go-wca`），系统回环 + 麦克风混音 AAC 48kHz |
| 本地 OCR | PP-OCR（`internal/localocr`） |
| 翻译 | 本机 Windows OCR 定位 + DeepSeek 视觉模型（Key 用 Windows DPAPI 加密保存在 `%APPDATA%\ClipRecorder\deepseek-key.dat`） |

## 下载与构建

从 [Releases](https://github.com/soidaken/ClipRecorder/releases) 下载 `ClipRecorder-Setup.exe`（安装到 `%LOCALAPPDATA%\Programs\ClipRecorder`），或自行构建：

```powershell
go run .
.\build.ps1            # dist\ClipRecorder.exe
.\build-installer.ps1  # dist\ClipRecorder-Setup.exe（需 Inno Setup 6）
```

系统要求：Windows 10 / 11，64 位。

## 限制

- 不录制鼠标指针；录制中不能切换声音设备。
- DRM 保护内容可能录成黑屏。
- 复杂多栏、艺术字体、旋转文字的翻译排版无法保证与原图一致。

## 许可证

[MIT](LICENSE)
