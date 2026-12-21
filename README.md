# Tool 工具集

仓库包含 6 个可独立运行的工具和 1 个 Go 升级组件。各项目独立构建，运行命令请在对应子目录中执行。Go 版本要求见各目录的 `go.mod`。

## Web 服务

| 项目 | 用途 | 启动命令 | 默认端口 |
| --- | --- | --- | --- |
| [timer](timer/) | 管理定时任务，支持 Go 脚本、HTTP 请求、Shell 命令和 Webhook，可查看执行日志 | `go run ./cmd/server` | 8078 |
| [forward](forward/README.md) | 将本地端口收到的数据转发到指定地址，支持在网页上管理转发规则 | `go run ./cmd/web` | 8079 |
| [website](website/) | 将指定目录作为静态网站提供访问 | `go run . -root ./dist -port 8080` | 80 |

### 启动定时器

从仓库根目录执行以下命令，然后打开 [定时器管理页](http://localhost:8078/)。

```sh
cd timer
go run ./cmd/server
```

定时器默认使用 `timer/data/database/timer.db`，端口转发工具默认使用 `forward/data/forward.db`。两者也提供 Windows 托盘入口，可在对应项目目录执行 `go run ./cmd/tray`。

静态网站示例使用 8080 端口，运行前请将网站文件放入 `website/dist/`，或将 `-root` 改为已有的网站目录。省略 `-root` 时会公开当前工作目录，请明确指定要发布的目录。

## Windows 桌面工具

| 项目 | 用途 | 运行方式 |
| --- | --- | --- |
| [compound-interest](compound-interest/) | 复利计算器 | `go run .` |
| [任务栏指标](任务栏指标/) | 点击托盘图标查看自选股价格和涨跌幅，可在设置页管理股票列表 | 运行 `TaskbarStock.exe` |
| [radiobar](radiobar/README.md) | 桌面网络电台，支持搜索、收藏、切台和窗口置顶 | 运行 `radiobar.exe`，或按[开发指南](radiobar/docs/DEVELOPMENT.md)构建 |

## Go 组件

[upgrade](upgrade/) 用于给 Go 程序接入自动升级，支持下载、校验、重试和备份。通过 `Stop` 和 `Start` 回调控制程序启停，接入方式见[示例代码](upgrade/example/main.go)。
