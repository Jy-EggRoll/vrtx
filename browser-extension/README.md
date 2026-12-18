# VRTX Browser Tabs

这是一个无界面的 Chrome Manifest V3 扩展，只负责向 VRTX 提供当前标签页、网页图标，并执行标签页激活命令。使用入口仍然是 VRTX 的 WindowJump。

WindowJump 默认在搜索结果中同时显示标签页；输入 `t ` 前缀或附加 ` t` 后缀时，仅搜索标签页。

## 安装

使用 VRTX 安装器时，安装程序已经注册本地桥接程序。打开 `chrome://extensions`，启用“开发者模式”，选择“加载已解压的扩展程序”，然后选择 VRTX 安装目录中的 `browser-extension` 文件夹。

使用便携版时，先在解压目录运行：

```powershell
.\vrtx-bridge.exe register
```

随后按上面的步骤加载 `browser-extension` 文件夹。注册只写入当前用户的 Chrome 配置，不需要管理员权限。移动便携版目录后需要重新运行该命令；不再使用时可以运行 `.\vrtx-bridge.exe unregister`。

VRTX 更新后，如果浏览器仍在使用旧扩展文件，请在 `chrome://extensions` 中点击该扩展的“重新加载”。
