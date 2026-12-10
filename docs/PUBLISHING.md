# GitHub 发布准备

首个待发布包暂用 `0.1.0-preview` 标记。仓库名称为 `Chrona`，公开地址为 https://github.com/Ta-Xun/Chrona 。项目所有者尚未指定代码授权方案，当前未添加项目 `LICENSE`，第三方字体的授权文本已完整附带。

## 已包含的准备

- `.gitignore` 排除运行数据、密钥配置、聊天历史、令牌、调试记录和构建产物。
- 发布脚本采用明确的源码白名单，并检查常见凭据、邮箱和本机用户路径。
- 从隔离源码副本运行 `go test ./...`、`go vet ./...` 后编译 GUI 与命令行版。
- 使用 `-trimpath` 和 `-buildvcs=false` 避免把本机构建路径及工作区版本元数据带入产物。
- 便携包包含两份程序、使用说明、隐私说明和第三方字体授权，不包含运行产生的数据。
- 同步生成可独立构建的源码包与 SHA-256 校验文件。

## 生成发布文件

在 Windows x64、Go 1.24 或更新版本的环境中运行：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\prepare-release.ps1 -Version 0.1.0-preview
```

输出到 `dist/`，可用 `-OutputDirectory` 更改位置。脚本只更新同名压缩包与校验文件，不打包已有 `bin/`，也不读取 `%LOCALAPPDATA%` 中的应用数据。

在可交互桌面上发布前额外运行：

```powershell
$env:APPCLOCK_GUI_TEST = '1'
go test -count=1 ./...
Remove-Item Env:APPCLOCK_GUI_TEST
```

公开源码应提交源码、字体压缩资源、字体授权和文档。运行程序应上传至 GitHub Releases，附带 `SHA256SUMS.txt`。不要把 `bin/`、`dist/` 或本机数据目录上传到源码仓库。

## 待发布说明草案

Chrona首个预览版，适用于 Windows 10 / 11 x64。

- 本地采集应用启动、前台使用与后台驻留时间，按本地自然日统计。
- 总览、日周月报告、应用详情和手绘手账界面。
- 托盘后台运行，可选登录静默自启。
- 自选兼容 Chat Completions 的模型，支持历史会话与上下文摘录。
- JSON / HTML 导出与带令牌认证的本机 API。

首次解压后运行 `bin/Chrona.exe`，配置与数据会在本机新建。程序当前未签名。计时准确性受采集覆盖限制，无法还原未记录期间已退出进程的历史前台活动。完整计时口径见 README。

## 仓库与产物

源码发布至 `Ta-Xun/Chrona` 的 `main` 分支。便携包、源码包与校验文件通过 GitHub Releases 分发。发布前均从隔离副本构建并检查个人数据排除规则。
