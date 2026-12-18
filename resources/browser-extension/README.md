# VRTX Browser Tabs

这是一个无界面的 Chromium Manifest V3 扩展，可在 Edge 和 Chrome 中运行，只负责向 VRTX 提供当前标签页、网页图标，并执行标签页激活或关闭命令。使用入口仍然是 VRTX 的 WindowJump。

WindowJump 默认在搜索结果中同时显示标签页；输入 `t ` 前缀或附加 ` t` 后缀时，仅搜索标签页。

## 安装

VRTX 每次启动时都会幂等注册同目录的本地桥接程序，并同时写入 Edge 和 Chrome 的当前用户注册项。在 Edge 打开 `edge://extensions`，或在 Chrome 打开 `chrome://extensions`，启用“开发者模式”，选择“加载已解压的扩展程序”，然后选择 VRTX 目录中的 `browser-extension` 文件夹；也可以从 VRTX 设置页的“复制浏览器扩展目录”将该路径复制到剪贴板。

桥接程序也可以单独管理：

```powershell
.\vrtx-bridge.exe register
.\vrtx-bridge.exe cleanup
```

注册只写入当前用户的 Edge 与 Chrome 配置，不需要管理员权限。移动便携版目录后重新启动 VRTX 即可更新注册；卸载安装版时由 NSGo 在清理阶段自动注销。

`cleanup` 会删除当前用户下 Edge 与 Chrome 的 Native Messaging Host 注册项及共享清单，停止已连接的桥接进程，并删除临时标签页数据。便携版也可以在设置页确认执行同样的清理。浏览器保存的扩展记录需要在 `edge://extensions` 或 `chrome://extensions` 中移除；VRTX 下次启动会重新注册桥接程序，彻底移除时应先完成扩展清理，再删除便携目录。

VRTX 更新后，如果浏览器仍在使用旧扩展文件，请在 `edge://extensions` 或 `chrome://extensions` 中点击该扩展的“重新加载”。
