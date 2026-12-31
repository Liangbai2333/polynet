<div align="center">

<img src="assets/icon/app.svg" width="96" alt="">

# Polynet

**在一台电脑上同时连接多个 Tailscale 和 EasyTier 网络**

[English](README.md) · 简体中文

[快速开始](docs/getting-started.zh-CN.md) · [使用指南](docs/guide.zh-CN.md) · [命令行](docs/cli.zh-CN.md) · [代理配置](docs/proxy.zh-CN.md)

</div>

Polynet 是一款适用于 macOS 和 Windows 的开源组网客户端。它在本机统一管理多个网络的路由和 DNS。即使设备重名、网段重叠，也能同时访问各个网络中的设备和服务，无需修改远端配置。

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/readme/overview-dark.zh-CN.png">
  <img src="assets/readme/overview-light.zh-CN.png" alt="Polynet 在 macOS 上同时连接两个 Tailscale 网络 home、corp 和一个 EasyTier 网络 lab">
</picture>

图中的 `home` 和 `corp` 是两个独立的 Tailscale 网络，`lab` 是一个 EasyTier 网络。网络名就是本机访问设备时使用的 DNS 后缀。

```sh
ssh nas.home              # 家里的 NAS
open http://gitlab.corp   # 公司内网的 GitLab
ssh nas.lab               # 实验室的 NAS
```

## 主要功能

- **多网络连接** — 支持 Tailscale、自建 Headscale 和 EasyTier。各网络可独立暂停和恢复。切换 Wi-Fi 或唤醒电脑后，Polynet 会自动重连。
- **分域 DNS** — 除了 `设备名.网络名`，还可以使用 Tailscale 的 MagicDNS 全名和内部域名。设备名唯一时可直接使用短名称。
- **子网路由** — 默认接受 Tailscale 中已批准的子网路由和 EasyTier 成员宣告的私有网段。网段重叠时，本地局域网优先，Polynet 只为[重叠的部分](docs/guide.zh-CN.md#处理地址冲突)分配本地映射地址。
- **访问控制** — 默认只允许本机发起连接。可以按网络单独开放[入站访问](docs/guide.zh-CN.md#允许其他设备访问本机)，各网络之间保持隔离。
- **代理兼容** — 在 macOS 上可与 [mihomo 或 sing-box](docs/proxy.zh-CN.md) 的 TUN 模式同时使用。Windows 上的代理兼容性尚未验证。

Polynet 目前支持 IPv4 设备和子网，不支持 IPv6 和出口节点。

## 安装

Polynet 尚未发布安装包，目前需要从源码构建。桌面版包含后台服务和命令行工具，也可以[单独安装命令行和后台服务](docs/cli.zh-CN.md#安装)。

| 平台 | 系统要求 | 从源码构建 |
| --- | --- | --- |
| macOS | macOS 26 及以上，Apple 芯片 | [在 Mac 上使用 Xcode](docs/getting-started.zh-CN.md#mac) |
| Windows | Windows 11，x64 或 ARM64 | [在 macOS 或 Linux 上构建安装包](docs/getting-started.zh-CN.md#windows) |

目前已在 macOS 26 和 27 上测试。Windows 版仅在虚拟机中使用测试网络验证过。暂不提供 Linux 客户端。

从官方 Tailscale 客户端或 tailmux 迁移时，Polynet 会在每个 tailnet 中注册为新设备。请按[迁移指南](docs/getting-started.zh-CN.md#从别的客户端迁移)核对新设备的 IP 地址和访问权限。

## 工作原理

所有网络共用一张虚拟网卡。后台服务为每个网络运行一个独立的 `tsnet`（Tailscale）或 `easytier-go`（EasyTier）实例。加密、打洞和中转由各自的协议库负责。

DNS 和路由共用一张地址映射表。即使 `nas.home` 和 `nas.lab` 在各自网络中的 IP 相同，应用在本机解析到的也是两个不同的地址。Polynet 根据目标地址选择网络，在转发前还原设备的原始 IP。

[系统架构](docs/architecture.md) · [设计决策](docs/decisions.md) · [验证记录](docs/validation.md) · [路线图](docs/roadmap.md) · [全部文档](docs/README.md)

## 安全与隐私

- 后台服务需要系统权限来创建虚拟网卡、设置路由和分域 DNS。桌面应用以普通用户身份运行。
- 只有管理员和获授权的账户可以管理网络。**这台电脑上的其他账户也能访问已连接的网络。**
- 网络密码和登录状态仅保存在本机，文件只对系统和管理员开放，Polynet 不额外加密。
- Polynet 不收集遥测数据，默认关闭 Tailscale 日志上传。经你同意后，桌面应用每天向 GitHub 查询一次新版本。

发现安全漏洞时，请[私下报告](SECURITY.md)。

## 参与贡献

开发环境、提交信息和 PR 的约定见[贡献指南](CONTRIBUTING.md)（英文）。

## 许可证

Polynet 采用 [MIT 许可证](LICENSE)。[第三方依赖](docs/architecture.md#technology-stack)各自保留原许可证。Windows 版使用的预编译驱动 `wintun.dll` 另有[分发许可](internal/osnet/wintun/LICENSE.txt)。

<sub>Polynet 是独立项目，与 Tailscale 和 EasyTier 均无隶属关系。</sub>
