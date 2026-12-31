# Polynet 使用指南

[English](guide.md) · 简体中文

[快速开始](getting-started.zh-CN.md) · [命令行](cli.zh-CN.md) · [地址冲突](#处理地址冲突) · [配置文件](#配置文件) · [故障排查](#故障排查)

## 按名称访问设备

如果 `home` 和 `lab` 各有一台 `nas`，使用完整名称可以明确指定目标。

```sh
ssh nas.home
ssh nas.lab
polynet resolve nas
```

最后一条命令可以查出只写 `nas` 时会连到哪台设备。Polynet 按配置顺序选择第一个包含该设备名的网络。假设 `home` 排在前面，哪怕它临时掉线，`ssh nas` 也不会自动改连 `nas.lab`。

- Tailscale 的 MagicDNS 全名（例如 `nas.tail1234.ts.net`）和管理后台配置的内部域名（split DNS）仍可使用。
- EasyTier 使用成员的主机名。同一网络里有重名设备时，请以 `polynet status` 的结果为准。
- 在咖啡馆等不受信任的 Wi-Fi 下，建议使用 `nas.home`。访问 `http://nas` 时，浏览器还可能向本地网络查询短名称。

### 暂停和恢复

用 `polynet pause home` 暂停网络，`polynet resume home` 恢复。暂停会保留登录和配置，重启电脑后仍然生效。

**主动暂停会释放短名称、地址和子网。** 上例中，暂停 `home` 后，`nas` 可能指向 `nas.lab`。完整名称 `nas.home` 仍属于 `home`，在恢复前无法访问。需要退出登录时，先恢复网络。

## 处理地址冲突

假设两个网络里都有一台设备使用 `10.0.0.5`。运行下面的命令即可查到两台设备在本机对应的地址。

```sh
polynet resolve 10.0.0.5
```

`ADDRESS` 是设备在原网络中的地址，`LOCAL ADDRESS` 是本机应用应使用的地址。配置中靠前的网络保留原地址，另一台设备通常会得到一个以 `198.19` 开头的本地映射地址。使用 `nas.home` 这样的完整名称时，Polynet 会自动返回正确的地址。

本地局域网始终优先。例如远端设备和家里的打印机地址相同，直接访问这个 IP 仍会连到打印机。多个远端网络之间按配置顺序分配地址，建议把信任的网络排在前面。

## 允许其他设备访问本机

默认情况下，其他设备可以回复本机发起的连接，无法主动连接本机。要从手机 SSH 到这台电脑，可以为手机所在的 `home` 网络开启入站访问。

```sh
polynet inbound home on
```

开关对整个网络生效，无法限定到单台设备或端口。Tailscale 仍会执行 tailnet 的访问控制规则。**Polynet 对 EasyTier 网络没有按成员设置的访问规则。开启后，所有成员都可以尝试连接本机对外监听的服务。**

运行 `polynet inbound home off` 停止接受新连接。已有连接不会立即中断。如果已开启但仍连不上，请检查系统防火墙和服务的监听地址。只监听 `127.0.0.1` 的服务仅限本机访问。

## 访问远端子网

Polynet 默认接受 Tailscale 子网路由器和 EasyTier 成员宣告的子网。如果只需要访问设备本身，添加网络时指定 `--accept-routes=false`，或将已有网络后端配置中的 `acceptRoutes` 设为 `false`。

EasyTier 成员宣告子网无需审批。默认允许的范围包括网络自身的前缀和私有地址段 `10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`。其他网段会出现在 `polynet status` 里，但不会自动启用。确认需要后，可将相应前缀加入 `publicRoutes`。

## 配置文件

macOS 的配置文件位于 `/Library/Application Support/Polynet/config.json`，需要管理员权限才能编辑。应用和命令行都会更新这份文件。文件允许注释，下面的示例中，`home` 开启了入站访问，`lab` 使用默认设置。

```jsonc
{
  "networks": [
    {
      "name": "home",
      "inbound": true,
      "paused": false,
      "tailscale": {
        "hostname": "my-mac",
        "controlUrl": ""
      }
    },
    {
      "name": "lab",
      "easytier": {
        "networkName": "my-lab",
        "networkSecret": "…",
        "peers": ["tcp://node.example.com:11010"],
        "ipv4": "10.144.144.5/24"
      }
    }
  ]
}
```

手动修改后运行 `polynet reload`。如果校验失败，命令会指出有问题的字段，后台服务继续使用原配置。完整字段、默认值和校验规则见[配置参考](architecture.md#configuration-and-state-files)。

### 文件位置

| 项目 | macOS | Windows |
| --- | --- | --- |
| 提升权限 | `sudo` | 以管理员身份打开终端或编辑器 |
| 配置文件 | `/Library/Application Support/Polynet/config.json` | `C:\ProgramData\Polynet\config.json` |
| 日志 | `/Library/Logs/Polynet` | `C:\ProgramData\Polynet\logs` |
| 应用崩溃报告 | **控制台** 中的崩溃报告 | `%AppData%\Polynet\logs\crash.log` |
| 后台服务 | `/Library/PrivilegedHelperTools/polynet` | `C:\Program Files\Polynet` |

## 故障排查

### 后台服务没有启动，怎么办？

按 `polynet` 报错中的命令安装或启动服务。配置有误时，根据提示修正字段，Polynet 会在几秒内自动恢复。在 Mac 上，还要检查 **系统设置 → 通用 → 登录项与扩展** 中是否允许 polynet 在后台运行。在那里关闭后，后台服务会立即停止，重启电脑后也不会自动启动。

### IP 能连，为什么设备名解析失败？

先用 `polynet resolve nas.home` 检查映射，再用 `ping nas.home` 测试系统解析。Mac 上的 `host`、`nslookup` 和 `dig` 不遵循系统的分域 DNS 配置。浏览器指定了 **安全 DNS** 提供商时，改用系统 DNS 再试。使用代理时，参见[代理配置](proxy.zh-CN.md)。

### 名称和 IP 都连不上，该查哪里？

运行 `polynet status`，找到目标网络和设备。

| 现象 | 下一步 |
| --- | --- |
| `NEEDS_LOGIN` | 运行 `polynet login <网络>` |
| 其他非 `CONNECTED` 状态 | 查看网络下方的诊断信息 |
| 网络已连接，目标设备离线 | 确认远端设备已开机并接入该网络 |
| 提示要求网络流量日志 | 该 tailnet 要求上传日志，与 Polynet 当前的默认设置不兼容 |
| 设备在线仍无法访问 | 检查目标服务的监听地址、防火墙和 tailnet 对新设备的访问规则 |

### Windows 常见问题

- 入站访问已开启但程序仍不可达时，检查 **Windows 安全中心 → 防火墙和网络保护 → 允许应用通过防火墙**。
- 若其他程序独占 53 端口，`polynet status` 会显示占用者。此时仍可使用 IP 地址。
- 临时停用请在管理员终端运行 `polynet stop`。直接禁用虚拟网卡后，后台服务会重新启用它。

### 能和 VPN 同时使用吗？

在 macOS 上，Tailscale 和 EasyTier 的加密流量通常从物理网卡发出，绕过全局 VPN。Windows 上只有 EasyTier 采用这种方式，Tailscale 流量随系统路由经过 VPN。若 VPN 启用了禁止绕行的 kill switch，连接可能失败，尚未验证。

### 切换 Wi-Fi 或唤醒电脑后需要手动重连吗？

后台服务会自动重连。虚拟机测试中，恢复通常需要几秒到二十秒。合盖过夜和切换 Wi-Fi 的实机测试仍在[路线图](roadmap.md)上。

### Polynet 会上传哪些数据？

Polynet 不收集遥测数据，默认不上传 Tailscale 日志。连接 tailnet 仍需与控制服务器和中转服务器通信。经你同意后，桌面应用每天从 GitHub 下载一个小文件，查询是否有新版本。请求中不包含你和网络的任何信息。

### 如何报告问题？

请[新建 issue](https://github.com/Liangbai2333/polynet/issues/new/choose)。安全漏洞请[私下报告](../SECURITY.md)。

请附上 `polynet version`、`polynet status` 和 `sudo polynet logs -n 500` 的输出。发送前请遮盖设备名称、网络名称、地址及其他隐私信息。后台服务崩溃后，可在日志中找到崩溃报告路径。

## 术语

| 术语 | 含义 |
| --- | --- |
| 网络、tailnet | 一个网络可以是 EasyTier 网络或 Tailscale 网络。后者也叫 tailnet，包括自建 Headscale 管理的网络 |
| 控制服务器 | 管理 tailnet 的服务，通常由 Tailscale 或自建 Headscale 提供 |
| 节点 | 加入 EasyTier 网络时使用的入口，配置在 `peers` 中 |
| 对端、成员 | 同一网络里的另一台设备。EasyTier 网络中的设备也称为成员 |
| 中转 | 设备无法直连时由服务器转发数据。Tailscale 的中转服务称为 DERP |
| 后台服务、本地 API | `polynet daemon` 负责连接和转发，桌面应用与命令行通过本地 API 管理它 |
| 操作员 | 列在 `operators` 中、获准管理 Polynet 的账户 |
| 本机 TUN、`L` | Polynet 创建的虚拟网卡（utun 或 Wintun）及其地址，默认为 `198.19.0.1` |
| 映射地址（`fakeip`） | Polynet 用来区分重叠地址的本地 IP，默认从 `198.19.0.0/18` 分配 |
| 代理假 IP（fake IP） | 代理给域名分配的临时地址，例如 `198.18.0.0/15` 中的地址，与 Polynet 的地址映射用途不同 |
| 入站访问 | 其他设备主动连接本机，默认关闭 |
| 短名称 | 不含网络后缀的设备名，例如 `nas` |
| ADR | 一条[设计决策记录](decisions.md)，例如 ADR-028 |
