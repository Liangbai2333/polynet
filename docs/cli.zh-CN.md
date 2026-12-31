# Polynet 命令行

[English](cli.md) · 简体中文

桌面应用安装后台服务时会一并安装 `polynet`。如果只用终端，可以[单独安装命令行和服务](#安装)。

```sh
polynet status            # 查看网络和设备
polynet resolve nas       # 查看短名称指向哪台设备
polynet pause home        # 暂停 home
polynet resume home       # 恢复连接
polynet logs -f           # 持续查看日志
```

## 命令速查

| 操作 | 命令 |
| --- | --- |
| 列出网络和设备 | `polynet status` |
| 只列出网络 | `polynet net list` |
| 添加或移除网络 | `polynet net add …`、`polynet net remove <网络>` |
| 登录或退出 tailnet | `polynet login <网络>`、`polynet logout <网络>` |
| 暂停或恢复连接 | `polynet pause <网络>`、`polynet resume <网络>` |
| 查看或修改入站设置 | `polynet inbound <网络> [on\|off]` |
| 查询设备名称或 IP 对应的网络 | `polynet resolve nas.home` |
| 查看日志或跟踪新日志 | `polynet logs`、`polynet logs -f` |
| 重新加载配置 | `polynet reload` |
| 停止或启动后台服务 | `sudo polynet stop`、`sudo polynet start` |
| 查看客户端和后台服务版本 | `polynet version` |
| 生成 Shell 补全脚本 | `polynet completion <shell>` |

运行 `polynet <命令> --help` 查看参数。Mac 示例中的 `sudo` 在 Windows 上对应以管理员身份打开终端。

## 用命令行添加网络

给网络取一个只在本机使用的名称，例如 `home`。这个名称也是设备的域名后缀。长度为 1 至 63 个字符，可包含小写字母、数字和连字符，首尾不能用连字符。公共域名后缀（如 `com`、`app`、`work`）和保留名称（如 `local`）不可用。

### Tailscale 与 Headscale

```sh
polynet net add home --type tailscale
polynet login home
```

在浏览器中完成授权。使用自建 Headscale 时，在第一条命令末尾加上 `--control-url https://hs.example.com`，将示例地址换成你的控制服务器地址。

### EasyTier

这里的 `lab` 是本地名称，`my-lab` 是 EasyTier 网络中各成员共用的名称。请替换示例中的网络名称、节点地址和本机 IP。可以重复使用 `--peer` 指定多个节点。

```sh
polynet net add lab --type easytier \
  --network-name my-lab --secret-stdin \
  --peer tcp://node.example.com:11010 --ipv4 10.144.144.5/24
```

按提示输入密码。终端不会回显密码，命令历史中也不会出现密码。脚本可以通过标准输入提供密码。

运行 `polynet status` 查看结果。`CONNECTED` 表示已连接，设备列表中显示的名称可以直接用于访问。

### 网络选项

| 选项 | 用途 |
| --- | --- |
| `--hostname` | 指定本机在该网络内的设备名称 |
| `--accept-routes=false` | 忽略其他设备宣告的子网 |
| `--public-route` | 允许 EasyTier 使用额外的地址段，可重复指定 |
| `polynet login home --no-browser` | 只显示授权链接，由用户选择浏览器 |
| `polynet login home --auth-key-stdin` | 从标准输入读取 Tailscale 授权密钥 |

`pause` 保留登录和设置，`logout` 退出 tailnet，`net remove` 移除网络配置。建议先恢复已暂停的 tailnet 再移除，否则可能还要去管理后台删除设备记录。

## 日志和脚本

`polynet logs` 默认显示最近 200 条记录。`-n` 或 `--lines` 最多指定 10000 条，`-f` 或 `--follow` 持续输出新日志。后台服务停止时，命令会尝试直接读取日志文件，需要管理员权限。

```sh
polynet status --json
polynet resolve nas.home --json
polynet logs -n 50 -f
```

`--json` 使用 protobuf JSON 格式。`install`、`uninstall`、`start` 和 `stop` 在完成后输出一行 `ServiceResult`。字段定义见 [本地 API](architecture.md#local-api-and-command-line)。

## 安装

### macOS

仅安装命令行不需要 Xcode。安装 [mise](https://mise.jdx.dev) 后，在仓库根目录执行以下命令。

```sh
mise install
mise run build
sudo ./bin/polynet install
```

管理员日常使用无需 `sudo`。安装、卸载、停止和启动服务需要提升权限。要授权标准账户，管理员可以运行 `sudo polynet install --operator <用户名>`，即使服务已安装也可以。另一种方式是把用户名加入配置文件的 `operators`，再运行 `polynet reload`。

升级时用新编译的程序再次运行 `sudo ./bin/polynet install`。如果当前服务信任新版的更新签名，升级时可以省略 `sudo`。降级需要管理员权限和 `--allow-older`。

`sudo polynet uninstall` 默认保留设置、登录和日志。仅在需要清除这些数据时添加 `--purge`。

### Windows

PowerShell 使用反引号（`` ` ``）续行，也可以把多行命令合并成一行。需要管理员权限时，右键点击开始按钮，打开 **终端（管理员）**。

只需命令行时，可在 macOS 或 Linux 上运行 `GOOS=windows GOARCH=amd64 scripts/build.sh polynet.exe`（ARM 设备改用 `arm64`），也可在装有 Go 和 Git 的 Windows 上运行 `go build -o polynet.exe ./cmd/polynet`。在管理员终端里执行 `.\polynet.exe install` 安装或升级。用 `polynet uninstall` 卸载，`--purge` 会同时删除设置、登录和日志。

## 更新与回退

### 为自行构建的 Mac 版本签名

后台服务的更新签名与 macOS 验证应用来源的签名相互独立。如果愿意在每次升级时输入管理员密码，可以跳过本节。

> [!WARNING]
> 持有更新私钥的程序可以签署以 root 身份运行的代码。请限制对私钥文件的访问，切勿分享或提交它。

在仓库根目录生成一次密钥。之后每次构建都需要设置 `POLYNET_SIGNING_KEY`，并确保工作区没有未提交的改动。

```sh
go run ./internal/update/sign new ~/.config/polynet/signing-key.pem
export POLYNET_SIGNING_KEY=~/.config/polynet/signing-key.pem
mise run build
```

构建桌面应用时，最后一步改为在 `apps/macos` 下运行 `mise run release`。首次使用新密钥签名的版本仍需管理员密码。私钥丢失后可以生成新密钥，在下次升级时重新授权。

### 回退 Mac 版本

用旧版程序运行 `sudo <旧版程序路径> install --allow-older`。应用内的程序位于 `Polynet.app/Contents/Helpers/polynet`。回退后，应用不会再自动安装刚才回退的版本，仍可在左下角手动更新。

## 开发模式

`polynet daemon` 在前台运行服务，`--debug` 开启调试日志。`--dev` 使用单独的开发目录和通信端点，普通用户在此模式下可以连接网络和查看状态，无法转发数据包。客户端可用 `--socket` 指定端点。管理已安装服务的命令不接受 `--dev` 或 `--socket`。

[快速开始](getting-started.zh-CN.md) · [配置文件](guide.zh-CN.md#配置文件) · [故障排查](guide.zh-CN.md#故障排查)
