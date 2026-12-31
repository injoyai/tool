# Tool 工具集

仓库包含 5 个可独立运行的工具和 1 个 Go 升级组件。各项目独立构建，运行命令请在对应子目录中执行。Go 版本要求见各目录的 `go.mod`。

## Web 服务

| 项目 | 用途 | 启动命令 | 默认端口 |
| --- | --- | --- | --- |
| [timer](timer/) | 管理定时任务，支持 Go 脚本、HTTP 请求、Shell 命令和 Webhook，可查看执行日志 | `go run ./cmd/server` | 8078 |
| [forward](forward/README.md) | 在同一画布管理多个监听，共享按 IP、域名、数据或 JavaScript 分流的规则和转发目标 | `go run ./cmd/web` | 配置为 8078，未配置时为 8079 |

### 启动定时器

从仓库根目录执行以下命令，然后打开 [定时器管理页](http://localhost:8078/)。

```sh
cd timer
go run ./cmd/server
```

定时器默认使用 `timer/data/database/timer.db`，端口转发工具默认使用 `forward/data/forward.db`。两者也提供 Windows 托盘入口，可在对应项目目录执行 `go run ./cmd/tray`。

### 定时器通知

从 [Server酱 Max 控制台](https://max.ft07.com/) 的「Key 管理」复制 `scx-` 开头的 SendKey，在运行 timer 的电脑上设置环境变量 `SERVERCHAN_SENDKEY`，或在配置文件中填写 `notice.serverchan.key`（见[配置示例](timer/config/config.yaml.exmplate)）。非空的 `SERVERCHAN_SENDKEY` 优先。

- Windows 托盘版依次查找 `%USERPROFILE%\AppData\Local\injoy\timer\config\config.yaml`、`timer.exe` 所在目录下的 `config\config.yaml`、工作目录下的 `config\config.yaml`，使用首个非空的通知密钥。登录密码等其他配置仍从工作目录和环境变量读取。
- 服务端读取工作目录下的 `config/config.yaml`，Docker 容器内为 `/app/config/config.yaml`。

修改后退出并重新启动 timer。程序会按密钥自动选择[专属推送地址](https://doc.max.ft07.com/quickstart/)。

Go 脚本继续调用 `i.ServerChan("任务完成", "消息正文")`，返回值为 `error`。Linux 的 `i.Notice(title, msg)` 共用该配置，Windows 的 `i.Notice(msg)` 仍发送桌面通知。旧版 `sctp` 和 `SCT` 密钥继续使用原接口。

测试时用 `fmt.Println(i.ServerChan("测试", "来自 timer"))` 查看返回值。`<nil>` 表示服务端已受理。遇到连接中断或超时，先查看控制台的推送记录，以免重复发送。

## Windows 桌面工具

| 项目 | 用途 | 运行方式 |
| --- | --- | --- |
| [compound-interest](compound-interest/) | 复利计算器 | `go run .` |
| [任务栏指标](任务栏指标/) | 点击托盘图标查看自选股价格和涨跌幅，可在设置页管理股票列表 | 运行 `TaskbarStock.exe` |
| [radiobar](radiobar/README.md) | 桌面网络电台，支持搜索、收藏、切台和窗口置顶 | 运行 `radiobar.exe`，或按[开发指南](radiobar/docs/DEVELOPMENT.md)构建 |

## Go 组件

[upgrade](upgrade/) 用于给 Go 程序接入自动升级，支持下载、校验、重试和备份。通过 `Stop` 和 `Start` 回调控制程序启停，接入方式见[示例代码](upgrade/example/main.go)。
