# GitHub 发布准备

当前发布版本为 `1.0.1`，仓库为 [Ta-Xun/Chrona](https://github.com/Ta-Xun/Chrona)。项目代码采用根目录 [MIT 许可证](../LICENSE)。第三方字体与 Go 组件保留各自授权，相关许可文本随两个 ZIP 一并分发。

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
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\prepare-release.ps1 -Version 1.0.1
```

输出到 `dist/`，可用 `-OutputDirectory` 更改位置。脚本只更新同名压缩包与校验文件，不打包已有 `bin/`，也不读取 `%LOCALAPPDATA%` 中的应用数据。

在可交互桌面上发布前额外运行：

```powershell
$env:APPCLOCK_GUI_TEST = '1'
go test -count=1 ./...
Remove-Item Env:APPCLOCK_GUI_TEST
```

公开源码应提交源码、字体压缩资源、字体授权和文档。运行程序应上传至 GitHub Releases，附带 `SHA256SUMS.txt`。不要把 `bin/`、`dist/` 或本机数据目录上传到源码仓库。

## v1.0.1 发布说明

本次只补充授权、反馈与安全报告说明，并重新打包；软件功能、界面、采集与统计逻辑均未修改。

- 添加 MIT `LICENSE`，保留第三方字体授权，并补充 Go 组件许可文本。
- README 增加 Issues 反馈入口，添加简短 Bug 模板与附件隐私提醒。
- 添加 `SECURITY.md`，启用 GitHub 私密漏洞报告。
- 便携版与源码包均附带 `LICENSE`、安全报告说明及第三方授权。

旧标签及旧版本附件保留，不移动、覆盖或删除 `v1.0.0` 等历史标签。`v1.0.1` 使用新标签与独立附件。

此次没有添加 CI，也没有进行 EXE 签名。现有测试通过记录不代表仓库已经配置持续集成。

## 仓库与产物

源码发布至 `Ta-Xun/Chrona` 的 `main` 分支。便携包、源码包与校验文件通过 GitHub Releases 分发。发布前均从隔离副本构建并检查个人数据排除规则。
