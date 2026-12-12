# 进阶用法与技术说明

[返回 Chrona 使用介绍](../README.md)

这里整理命令行、数据导出、本机 API、详细计时规则与源码构建方法。

## 命令行查询与采集

以下命令在解压目录或仓库根目录的 PowerShell 中运行。日常查看用量直接打开 `bin/Chrona.exe` 即可。

```powershell
& '.\bin\ChronaCLI.exe' report
& '.\bin\ChronaCLI.exe' timeline -app wallpaper
& '.\bin\ChronaCLI.exe' collect
```

命令行采集器用 Ctrl+C 停止并保存。试跑可以使用 `collect -duration 15s -db 路径`，查询命令接受同一个 `-db` 参数。采集器每 5 秒保存一次进度。

如果已有命令行采集器正在写入同一个数据库，主窗口会读取它保存的数据；停止该采集器后，托盘程序会接手记录。

## 登录启动排查

Windows「启动应用」中的名称为 `Chrona`。在软件「设置」开启后会读回启动命令与 Windows 的允许状态；启用失败会提示，不会只因注册表中存在一个名字就显示成功。

```powershell
& '.\bin\ChronaCLI.exe' startup          # 查看实际状态
& '.\bin\ChronaCLI.exe' startup -enable  # 修复当前路径并重新启用
& '.\bin\ChronaCLI.exe' startup -disable # 关闭登录启动
& '.\bin\ChronaCLI.exe' quit             # 保存并退出托盘程序，便于升级
```

CLI 会登记同目录的 GUI 程序 `Chrona.exe`，不会在登录时打开命令行窗口。启动项按当前 Windows 用户保存，无需管理员权限。新安装的自启动默认关闭，打开软件即开始本次采集；按需开启登录启动后才会在以后的登录时启动。

升级时会把旧名 `AppClockTimer` 迁移为 `Chrona`，并更新移动后的程序路径；迁移不会擅自解除 Windows 中已有的禁用选择。用户主动重新开启后，才会修复对应的允许状态。程序如果在数据库或桌面初始化时遇到临时错误，会显示异常并继续重试。

`%LOCALAPPDATA%\AppClock\startup.log` 记录启动模式、`collector_ready` 和错误，自动保留一份轮转日志。看到 `collector_ready` 表示采集器已经初始化并写入首个数据库快照。排查时还应检查数据库心跳是否持续更新。此日志不会包含应用用量、对话或模型密钥。

便携程序必须保存在每次登录都能访问的固定本地目录。未采集期间的具体前台使用情况无法追溯恢复；被系统禁用、文件被移走、退出程序或关机期间也无法记录。

## 月度 JSON

```powershell
& '.\bin\ChronaCLI.exe' month
& '.\bin\ChronaCLI.exe' month -month 2026-12
```

`month` 默认读取本月，输出 `schema_version: 1` 的 JSON。它使用与「本月」面板相同的日常统计，支持用 `-db` 选择本地数据库。时长字段都以秒为单位。日期按电脑本地时间分组，区间起止和报告时间带时区偏移。

- `coverage` 表示已过天数、有采集的天数、已采集时长和未采集时长。今天只算到报告生成时间，未来日期单独标记。
- `totals` 单列前台时长、计入前台的空闲时长、历史扣除时长和前台状态未知的时长。日均用量按有采集的天数计算，无采集时为 `null`。
- `days` 包含每天的覆盖状态、首次和末次已计入的前台时间，以及前台用量排名前三的应用。
- `apps` 包含应用名、用于关联的 ID、使用天数、前台时长、后台时长和空闲修正。`running_seconds` 是运行时长，其中 `inferred_running_seconds` 来自 Windows 进程创建时间。应用 ID 可用于关联每天的榜单，导出数据只包含应用名和汇总，不附带可执行文件路径。
- `local_hour_profile` 按当地钟点汇总前台时长和采集覆盖，便于分析一天中哪些时段最常用电脑。

## 导出 HTML 报告

```powershell
& '.\bin\ChronaCLI.exe' month -month 2026-12 -format html |
  Set-Content -LiteralPath '.\2026-12-用量报告.html' -Encoding utf8
```

## 本机 API

在托盘菜单点「开启本机 API」，地址是 `http://127.0.0.1:8765`。从同一菜单可以关闭，退出 Chrona 也会关闭由它启动的 API。用命令行单独运行时，`api -port 8765` 启动服务，Ctrl+C 关闭。默认令牌保存在 `%LOCALAPPDATA%\AppClock\api.token`，命令行接受 `-db` 和 `-token-file`。

| 请求 | 返回 |
|---|---|
| `GET /v1/usage/month?month=2026-12` | 与月度 JSON 相同的汇总。省略月份时返回本月。 |
| `GET /v1/usage/day?date=2026-12-04` | 当天的采集覆盖、用量、小时分布和应用。省略日期时返回当天。 |
| `GET /v1/usage/day?date=2026-12-04&app_id=应用ID` | 指定应用的用量和时间片。片段带前台、后台或未知状态，并标记空闲修正结果。 |

```powershell
$token = (Get-Content -LiteralPath "$env:LOCALAPPDATA\AppClock\api.token" -Raw).Trim()
$headers = @{ Authorization = "Bearer $token" }
$month = Invoke-RestMethod -Uri 'http://127.0.0.1:8765/v1/usage/month' -Headers $headers
```

API 只监听本机回环地址并要求 Bearer 令牌。由这台电脑上的 AI 客户端或本地桥接工具发起查询。

## 计时口径

- 扫描当前会话的进程，默认每 3 秒刷新一次。短于扫描间隔、且从未获得前台焦点的进程可能漏记。进程退出时间按观察时间显示。
- 应用按可执行文件路径归并。同一路径的进程只累计一份应用时长。Wallpaper Engine 的几个常用进程合并为一个应用。
- 日常使用显示常见应用、前台出现过的普通应用，以及能用自身产品信息识别的后台应用。过滤发生在显示时。已知属于同一应用的记录合并时，重叠时段只累计一次。
- 每天从电脑当地时间 00:00 开始统计。发现仍在运行的进程后，可以根据 Windows 提供的创建时间补计运行时长。总览的运行时长由前台、后台和其他时长组成，其他时长包括补计、状态未知和历史扣除的片段。报告显示其中补计了多久。
- 前后台时长依赖采集时的窗口状态。已知的睡眠、手动暂停和时钟断档不补计。开启「登录 Windows 时启动」后，Chrona 在登录时静默开始采集。
- 未运行采集器期间，已经退出的进程及当时的前台活动无法事后完整还原。运行补计与已观察到的前后台时长分别统计。
- 锁屏后应用继续按后台计时，睡眠暂停。时间线保留采集启停和异常时钟断档。默认使用普通用户权限。

## 从源码构建

需要 Windows x64 和 Go 1.24 或更新版本。项目没有第三方 Go 模块依赖。字体压缩资源已包含在源码内。

```powershell
go build -trimpath -buildvcs=false -ldflags '-s -w -H=windowsgui' -o '.\bin\Chrona.exe' .
go build -trimpath -buildvcs=false -ldflags '-s -w' -o '.\bin\ChronaCLI.exe' .
go test ./...
go vet ./...
```

在可交互的 Windows 桌面上，设置 `APPCLOCK_GUI_TEST=1` 后运行 `go test -count=1 ./...`，可额外检查日期切换、图表重绘与离线字体加载。

生成经过文件白名单与敏感内容检查的发布包：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\prepare-release.ps1
```

产物位于 `dist/`，包含 Windows 便携版、源码压缩包和 SHA-256 校验文件。打包会从干净的源码副本运行测试和构建。发布流程与当前待确认事项见 [GitHub 发布说明](PUBLISHING.md)。
