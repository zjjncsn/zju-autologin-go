# ZJU AutoLogin Go

用 Go 实现的浙江大学校园网 Srun 登录和断线重连工具。面向 OpenWrt 路由器，也可在 Windows 或 Linux 电脑上运行。发布产物是单个二进制，运行时无需 Python。当前面向单 WAN、IPv4 接入。

## 快速开始

需要 Go 1.21 或更新版本。在仓库根目录执行：

```sh
go run . setup
go run . check --internet
go run . watch
```

首次运行 `setup` 会先探测接入点 `ac_id`，再交互输入账号和密码。门户只给出候选编号时会询问确认，探测失败时可手填登录页上的编号。已有配置默认沿用保存的编号。更换接入点后，用 `setup --ac-id auto` 重新探测，或用 `setup --ac-id 79` 跳过探测直接指定编号。`79` 仅是一个示例。

`watch` 默认每 60 秒检查一次，仅在门户明确报告离线时尝试重登。按 `Ctrl+C` 结束前台守护。

只想临时登录时，可以在当前会话离线后执行：

```sh
go run . login --prompt --ac-id 79
```

`--prompt` 的凭据只用于当次登录，已经在线时会直接返回 `online`。收到 `login accepted` 后，可以用 `check --internet` 核实门户认证和外网是否恢复。

## 命令与配置

| 命令 | 用途 |
| --- | --- |
| `setup` | 探测接入点并保存凭据，更新时保留其他现有字段。可用 `--ac-id auto` 重新探测，`--interval` 修改检查间隔。 |
| `check` | 查询门户认证状态。加 `--internet` 可独立探测外网。 |
| `login` | 确认明确离线后，用已有配置登录。加 `--prompt` 可临时输入凭据。 |
| `logout` | 结束本机当前的校园网会话并复查。先停止保活，避免下一轮重新登录。 |
| `watch` | 前台运行保活。支持配置热加载、登录失败退避和可选的心跳文件。 |
| `status` | 显示 OpenWrt 服务、自启状态和最近一次心跳。在电脑上可指定 `--heartbeat 路径`。 |
| `diagnose` | 分项检查配置、DNS、IPv4/TLS、门户认证状态和外网。 |

除 `status` 外，各命令均支持 `--config 路径`。默认配置位于：

- **Windows**：`%APPDATA%\zju-autologin-go\config.json`
- **OpenWrt / Linux**：`/etc/zju-autologin/config.json`

Go 版兼容 Python 版使用 `password_b64` 的文件配置。Base64 可以还原为原密码，配置文件依靠文件权限保护。Linux 使用 `0600`，Windows 保存时为文件设置仅允许运行用户访问的 ACL。请勿把真实凭据或配置上传到 GitHub。

`check` 的退出码为 `0`（在线）、`1`（明确离线）、`2`（未知或错误）。开启 `--internet` 后，门户在线但外网探测未通过也返回 `1`。门户未知或查询出错时仍返回 `2`。

## 从源码构建

```sh
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o zju-autologin-linux-arm64 .
```

如果在 PowerShell 中交叉编译，可在单独的终端设置：

```powershell
$env:GOOS = 'linux'
$env:GOARCH = 'arm64'
$env:CGO_ENABLED = '0'
go build -trimpath -ldflags '-s -w' -o zju-autologin-linux-arm64 .
```

## OpenWrt 安装和升级

从 Release 下载匹配路由器架构的二进制并上传到路由器。以下以 ARM64 为例，在路由器上用 root 执行。请确保固件有系统 CA 证书包，例如 `ca-bundle`。

```sh
mkdir -p /opt/zju-autologin-go
cp ./zju-autologin-linux-arm64 /opt/zju-autologin-go/zju-autologin
chmod 755 /opt/zju-autologin-go/zju-autologin
```

首次安装运行 `/opt/zju-autologin-go/zju-autologin setup`。已有兼容配置时可以跳过。
运行 `/opt/zju-autologin-go/zju-autologin check --internet` 查看门户和外网状态。

把下面的内容保存为 `/etc/init.d/zju-autologin-go`：

```sh
#!/bin/sh /etc/rc.common
START=99
USE_PROCD=1

start_service() {
    mkdir -p -m 0700 /tmp/zju-autologin-go
    procd_open_instance
    procd_set_param command /opt/zju-autologin-go/zju-autologin watch \
        --heartbeat /tmp/zju-autologin-go/heartbeat
    procd_set_param respawn 3600 5 0
    procd_set_param stderr 1
    procd_close_instance
}
```

```sh
chmod 755 /etc/init.d/zju-autologin-go
/etc/init.d/zju-autologin-go enable
/etc/init.d/zju-autologin-go start
/opt/zju-autologin-go/zju-autologin status
```

升级时，先用新二进制检查当前网络，再备份并替换，最后重启服务。配置文件继续使用现有的 `/etc/zju-autologin/config.json`：

```sh
bin=/opt/zju-autologin-go/zju-autologin
cp ./zju-autologin-linux-arm64 "$bin.next" &&
    chmod 755 "$bin.next" &&
    "$bin.next" check --internet &&
    cp "$bin" "$bin.prev" &&
    mv "$bin.next" "$bin" &&
    /etc/init.d/zju-autologin-go restart
"$bin" status
```

需要回退时用 `mv /opt/zju-autologin-go/zju-autologin.prev /opt/zju-autologin-go/zju-autologin` 恢复上一版，再执行 `/etc/init.d/zju-autologin-go restart`。

诊断用 `/opt/zju-autologin-go/zju-autologin diagnose`，服务日志用 `logread -e zju-autologin-go`。要在路由器上主动注销，先停保活，再运行：

```sh
/etc/init.d/zju-autologin-go stop
/opt/zju-autologin-go/zju-autologin logout
```

路由器注销会影响通过它上网的设备。迁移时每条 WAN 只需运行一个保活进程。

`watch` 每轮开始时读取配置。凭据或认证目标改变后会清除原有退避，配置无效时暂停自动登录。门户明确报告 BAS 超时时，两秒后补试一次。普通登录失败会指数退避，认证被拒会暂停一小时。

## GitHub Release

[发布工作流](.github/workflows/release.yml) 在 Release 草稿阶段运行。GitHub 保存草稿时不会触发 Actions 的 [Release 事件](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#release)，因此需要手动运行一次：

1. 把工作流推到默认分支，再创建并推送要发布的 Git 标签，例如 `v1.0.0`。
2. 在 GitHub 新建 Release，选中该标签，点 **Save draft**。
3. 在 **Actions → Build draft release binaries → Run workflow** 输入同一个标签。工作流会核对草稿和标签，然后构建并上传附件。
4. 确认草稿包含以下二进制、`SHA256SUMS.txt`、`LICENSE` 和 `THIRD_PARTY_NOTICES` 后，再点 **Publish release**。

| 平台 | 架构 | 文件名 |
| --- | --- | --- |
| Linux / OpenWrt | x86-64、ARM64、ARMv7 | `zju-autologin-linux-amd64`、`zju-autologin-linux-arm64`、`zju-autologin-linux-armv7` |
| Windows | x86-64、ARM64 | `zju-autologin-windows-amd64.exe`、`zju-autologin-windows-arm64.exe` |
| macOS | Intel、Apple Silicon | `zju-autologin-darwin-amd64`、`zju-autologin-darwin-arm64` |

在 RD03v2 等 ARM64 路由器上下载 `zju-autologin-linux-arm64`。上传步骤只接受仍处于草稿状态的 Release，也适用于启用了 [不可变 Release](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases) 的仓库。

也可以在仓库根目录用 Bash 和 `sha256sum` 本地生成同一组文件：

```sh
bash .github/scripts/build-release.sh dist
(cd dist && sha256sum --check SHA256SUMS.txt)
```

## 项目结构

`main.go` 是程序入口。其余源码按功能分布在 `internal/` 中：

- `cli`：参数解析和命令分发
- `config`：配置读写及文件权限
- `portal`：Srun 门户及认证协议
- `watch`：保活、退避和配置热加载
- `prompt`：终端交互输入
- `internet`：外网连通性探测
- `service`：OpenWrt 服务与心跳状态
- `diagnostics`：只读网络诊断

## 许可证

本项目使用 [MIT 许可证](LICENSE)，并保留了 Python 上游的版权声明。随二进制分发的
Go 运行时及相关依赖适用 BSD-3-Clause，声明见 [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES)。
重新分发二进制时请一并提供这两份文件。

## 参考项目

- [Xinzhe99/zju-autologin](https://github.com/Xinzhe99/zju-autologin)：原 Python 客户端。Go 版参考了其 Srun 协议说明、配置格式、保活行为和回归测试向量。[上游 MIT 许可证](https://github.com/Xinzhe99/zju-autologin/blob/main/LICENSE)
- [n0sig/ZJU-Web-Auth-Bash](https://github.com/n0sig/ZJU-Web-Auth-Bash)：浙大校园网的 Bash 登录客户端，用于对照门户登录流程。
