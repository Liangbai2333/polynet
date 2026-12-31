# 快速开始

[English](getting-started.md) · 简体中文

[Mac 桌面版](#mac) · [Windows 桌面版](#windows) · [仅安装命令行](cli.zh-CN.md#安装) · [更新与卸载](#更新与卸载)

首个版本发布前，需要从源码构建。如果已经在使用其他组网客户端，请先看[迁移说明](#从别的客户端迁移)。

| 平台 | 要求与测试范围 |
| --- | --- |
| macOS | Apple 芯片。已在 macOS 26 和 27 上测试。更早的版本未经测试，macOS 15 可能无法启动应用 |
| Windows | Windows 11，x64 或 ARM64。目前仅在虚拟机中使用测试网络验证过 |

当前版本不支持 Linux、IPv6 和出口节点。配置文件格式在正式发布前可能变化。

## Mac

先安装 Xcode（已用 27 构建）和 [mise](https://mise.jdx.dev)。mise 会安装项目指定版本的 Go。

```sh
git clone https://github.com/liangbai2333/polynet.git
cd polynet/apps/macos
mise install
mise run release
cp -R .build/xcode/Build/Products/Release/Polynet.app /Applications/
open /Applications/Polynet.app
```

## Windows

先克隆 [Polynet 仓库](https://github.com/liangbai2333/polynet)，在 macOS 或 Linux 上安装 [mise](https://mise.jdx.dev) 和 NSIS 的 `makensis`（macOS 可用 `brew install makensis`），然后在仓库根目录运行以下命令。

```sh
mise install
cd apps/desktop
mise run app
```

在 `apps/desktop/dist/` 中选择对应的安装包。Intel 和 AMD 处理器用 `amd64`，ARM 处理器用 `arm64`。将安装包复制到 Windows 电脑上，双击完成安装，从开始菜单打开 Polynet。

标准账户需要管理员批准安装。安装后，请管理员在 **终端（管理员）** 中运行 `polynet install --operator <用户名>` 授权。

## 连接第一个网络

在应用中点 **加入网络…**，填写本地名称。例如填 `home`，这个网络里的 `nas` 就可以用 `nas.home` 访问。本地名称只在这台电脑上生效，不能使用 `com`、`work` 等公共域名后缀。

- **Tailscale** 用户点 **继续登录**，在浏览器里完成授权。使用 Headscale 时，先填写控制服务器地址。
- **EasyTier** 用户填写已有网络的名称和密码、至少一个节点地址，以及本机在该网络中的 IP 地址和前缀长度。

Mac 首次连接时会请求管理员密码来安装后台服务。Windows 安装包已包含这一步。连接成功后，在 **设备** 页可以找到每台设备的完整名称。

例如，设备列表中有 `nas.home` 且设备已启用 SSH，就可以在终端运行 `ssh nas.home`。每次开机时后台服务会自动重连。添加第二个网络时，选一个不同的本地名称即可。

[设备名称和地址冲突](guide.zh-CN.md#按名称访问设备) · [命令行](cli.zh-CN.md) · [连接问题](guide.zh-CN.md#故障排查)

## 从别的客户端迁移

Polynet 需要为每个 tailnet 重新登录。在管理后台，本机会作为新设备出现，IP 也会变化。名称重复时，新设备名称可能带有 `-1` 后缀。请将原设备的访问控制、子网和固定地址设置迁移到新设备。

迁移前先停止具有相同路由的客户端，避免地址冲突。

- **Tailscale** — 从菜单栏退出官方客户端，并关闭 **登录时启动**。
- **tailmux** — 退出菜单栏应用后，确认后台服务也已停止。示例配置里的 `work` 是公共域名后缀，可改用 `office-net`。
- **EasyTier** — 停止同一网络的 `easytier-core`。沿用节点、网络名称和密码，`--ipv4` 填原地址。

确认一切正常后再卸载旧客户端，并在 tailnet 管理后台删除旧设备。过渡期间如需切回，在 Mac 上运行 `sudo polynet stop`，然后启动原客户端。

## 下载版的首次启动

请只从 [GitHub Releases](https://github.com/Liangbai2333/polynet/releases) 下载 Polynet。以下系统提示是在 macOS 26.5 和 Windows 11 虚拟机中安装 0.0.1 时记录的，在你的电脑上可能略有不同。

### macOS 下载版

1. 将下载的 Polynet 拖入 **应用程序**，双击打开。
2. 早期版本没有 Apple 开发者签名。若 macOS 提示无法验证应用，点 **完成**。
3. 确认下载来源后，在 **系统设置 → 隐私与安全性** 中找到 Polynet，点 **仍要打开**。在弹窗中再点一次 **仍要打开**，输入管理员密码。

这个选项通常只保留约一小时。找不到时，可以重新打开一次 Polynet。

### Windows 下载版

1. Intel 或 AMD 处理器选文件名带 `x64` 的安装包，ARM 处理器选 `arm64`。双击打开。
2. 安装包没有代码签名，Windows 会给出警告。请先确认下载来源，再继续。
   - 若 Microsoft Edge 提示该文件不常被下载，在下载列表中将鼠标移到文件上，点 **… → 保留**，再点 **删除** 旁的箭头，选择 **仍然保留**（Keep anyway）。
   - 若出现 **Windows 已保护你的电脑**，点 **更多信息 → 仍要运行**。
3. 在管理员权限提示中选择 **是**，再点 **安装**。安装完成后，从开始菜单打开 Polynet。

启用智能应用控制的电脑可能会直接阻止安装。

## 更新与卸载

更新保留设置和登录状态。网络会短暂断开，EasyTier 有时需要十几秒才能重连。Mac 后台服务更新后如果未能在 30 秒内启动，会自动回滚程序和配置。

下载版会询问一次是否每天向 GitHub 查询新版本。之后可以随时开关 **自动检查更新**，也可以手动点 **检查更新…**。这两项在 Mac 上位于 Polynet 菜单，在 Windows 上位于任务栏图标的右键菜单。从源码构建的版本不会检查更新。

**Mac** 上看到新版本提示时点 **更新**，应用会自动安装、重新打开并更新后台服务。前提是应用位于应用程序文件夹。也可以手动更新：退出应用，用新版替换旧版后重新打开，此时 macOS 可能要求再次确认来源。若左下角提示更新后台服务，点 **更新…**。从源码构建时，可以[单独签署后台服务更新](cli.zh-CN.md#为自行构建的-mac-版本签名)。

卸载时，先选菜单 **Polynet → 卸载…**，再删除应用。

> [!IMPORTANT]
> 直接把应用拖进废纸篓后，后台服务仍会运行。如果已经删了应用，请在终端运行 `sudo polynet uninstall`。加上 `--purge` 会同时删除设置、登录信息和日志。

**Windows** 上看到新版本提示时点 **下载…**，再运行新版安装包。每个下载的新版都可能再次触发签名提示。安装程序拒绝直接降级，需要先卸载再安装旧版。

要卸载 Windows 版，请到 **设置 → 应用 → 已安装的应用**。默认保留数据，勾选 **同时删除所有网络、设置和登录** 才会清除。

## 安全与隐私

后台服务需要系统权限才能创建虚拟网卡、配置路由和 DNS。桌面应用以普通用户身份运行。

- 管理员和获授权的账户可以管理网络。本机其他账户无法读取配置或日志，但也能访问已连接的网络。
- 密码和登录状态保存在本机，只有系统和管理员可读。Polynet 不额外加密这些文件。Mac 的存储目录为 `/Library/Application Support/Polynet`，Windows 为 `C:\ProgramData\Polynet`。
- Polynet 不收集遥测数据，默认关闭 Tailscale 日志上传。连接 tailnet 时，客户端仍会与控制服务器和中转服务器通信。经你同意后，桌面应用每天向 GitHub 查询一次新版本。
