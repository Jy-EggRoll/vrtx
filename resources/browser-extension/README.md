# VRTX Browser Tabs

这是一个无界面的 Chrome Manifest V3 扩展，只负责向 VRTX 提供当前标签页、网页图标，并执行标签页激活命令。使用入口仍然是 VRTX 的 WindowJump。

WindowJump 默认在搜索结果中同时显示标签页；输入 `t ` 前缀或附加 ` t` 后缀时，仅搜索标签页。

## 安装

VRTX 每次启动时都会幂等注册同目录的本地桥接程序。打开 `chrome://extensions`，启用“开发者模式”，选择“加载已解压的扩展程序”，然后选择 VRTX 目录中的 `browser-extension` 文件夹；也可以从 VRTX 设置页的“Chrome 扩展”直接打开该目录。

桥接程序也可以单独管理：

```powershell
.\vrtx-bridge.exe register
```

注册只写入当前用户的 Chrome 配置，不需要管理员权限。移动便携版目录后重新启动 VRTX 即可更新注册；卸载安装版时由 NSGo 在清理阶段自动注销。

VRTX 更新后，如果浏览器仍在使用旧扩展文件，请在 `chrome://extensions` 中点击该扩展的“重新加载”。
