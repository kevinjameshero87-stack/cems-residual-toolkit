# CEMS Residual Toolkit (`cems-doctor`)

> 面向 **银河麒麟 (Kylin V10 / V4)**、**统信 UOS (V20)** 及 Debian/Ubuntu 系信创终端的 `cn.com.vrv.cems` 客户端**卸载后残留体检、离线诊断采集与失效配置安全收尾工具套件**。

[![Release](https://img.shields.io/github/v/release/kevinjameshero87-stack/cems-residual-toolkit?label=Release)](https://github.com/kevinjameshero87-stack/cems-residual-toolkit/releases)
[![Build Status](https://img.shields.io/github/actions/workflow/status/kevinjameshero87-stack/cems-residual-toolkit/release.yml?branch=main&label=Build%20%26%20Test)](https://github.com/kevinjameshero87-stack/cems-residual-toolkit/actions)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

---

## 目录

- [一、项目背景与核心用途](#一项目背景与核心用途)
- [二、开发思路与工程架构演进](#二开发思路与工程架构演进)
  - [2.1 从“经验强删”到“基于包结构实证的精准治理”](#21-从经验强删到基于包结构实证的精准治理)
  - [2.2 为什么选择“静态 Go + 通用 Bash 双引擎 + tar.gz 双击套件”？](#22-为什么选择静态-go--通用-bash-双引擎--targz-双击套件)
  - [2.3 三层安全治理模型（非侵入边界 / 门禁自动收尾 / 高敏只读告警）](#23-三层安全治理模型非侵入边界--门禁自动收尾--高敏只读告警)
  - [2.4 桌面双击与跨终端兼容细节设计](#24-桌面双击与跨终端兼容细节设计)
- [三、检测与治理覆盖矩阵](#三检测与治理覆盖矩阵)
- [四、快速上手（桌面双击模式）](#四快速上手桌面双击模式)
- [五、命令行与批量运维用法 (CLI)](#五命令行与批量运维用法-cli)
- [六、从源码构建与自动化发版](#六从源码构建与自动化发版)
- [七、仓库目录结构](#七仓库目录结构)
- [八、常见问题 (FAQ)](#八常见问题-faq)
- [九、开源许可](#九开源许可)

---

## 一、项目背景与核心用途

在信创政企终端的日常运维与售后排障中，终端安全管控客户端（`cn.com.vrv.cems`）由于集成模块多（主框架、主审 EDP、行为审计 UEBA、移动存储管控 YDCC、内核/预加载保护等），涉及大量跨系统目录的手工文件分发、动态链接器预加载注入及系统服务注册。

即使终端**已经通过管理端策略或官方卸载程序走完了标准卸载流程**，现场仍频繁出现以下典型后遗症：

- **每次执行命令终端均刷出 `ERROR: ld.so: object '.../libvhook.so' from /etc/ld.so.preload cannot be preloaded`**；
- **系统已卸载客户端，但后台仍有 `vupgrade` 等守护进程驻留内存，或 `systemctl` 中残留多个 `failed` / `activating` 服务单元**；
- **每次登录银河麒麟 UKUI / 统信 UOS DDE 桌面，系统仍尝试拉起已不存在的托盘或用户自启动程序**；
- **现场终端处于内网隔离环境，一线人员不会敲命令行，远程技术支持难以快速获取完整的环境残留快照**。

### 本工具的三大核心用途

1. **零侵入健康体检 (`check`)**：在不修改任何系统文件的前提下，一次性排查软件包状态、残余进程、驻留内核模块、9 类动态链接器预加载库、9 个关联服务单元、桌面自启动项、包管理器包装痕迹、防火墙规则链与历史配置备份，支持文本报告与 `--json` 结构化输出（便于 Ansible / 巡检平台批量采集）。
2. **现场一键诊断包导出 (`export-bundle`)**：供一线运维或终端用户双击一键在桌面生成 `cems-diagnostic-<主机名>-<时间戳>.tar.gz`，内含可读体检报告、JSON 结构化数据以及 `/etc/os-release`、`/etc/ld.so.preload`、`/etc/ld.so.conf` 快照，方便直接回传二线研发/技术支持定位。
3. **已卸载后的失效配置安全收尾 (`clean-orphans`)**：在确认客户端已完成标准卸载（`dpkg` 状态为 `not-installed` 且安装目录已清空）后，自动创建全量回滚备份，并精准剔除指向已不存在文件的悬空预加载项、失效 systemd/SysV 服务单元、失效桌面自启动项与遗留空配置目录。

---

## 二、开发思路与工程架构演进

本工具并非简单的 `rm -rf` 清理脚本，而是针对信创终端的真实故障态与安全约束从头设计的工程化工具。核心开发思路体现在以下四个方面：

### 2.1 从“经验强删”到“基于包结构实证的精准治理”

传统现场排障脚本往往存在两个极端：要么粗暴执行 `rm -f /etc/ld.so.preload` 或清空 `/var/lib/dpkg/info/*`（极易误伤同机部署的其他安全保密组件、破坏包管理器数据库）；要么只依赖原包自带的 `prerm`/`postrm` 并仅检查 `vpengine`/`vwatch` 两三个进程，导致大量隐蔽残留漏检。

通过对客户端安装包维护脚本及子模块的系统梳理，我们将客户端在 `dpkg` 托管清单之外向操作系统写入的资源归纳为四类，并逐一对症治理：

1. **原卸载流程路径滞后导致的漏删**：例如打印水印模块将 `librnhook.so` 写入 `/lib/<arch>-linux-gnu/` 与 `/etc/ld.so.preload`，但部分版本 `prerm` 仍调用已废弃的旧路径 `gha/bin/waterMarkHook.sh -u`（实际位于 `cems/esa/data/watermarkmgt/waterMarkHook.sh`）；目录隐藏模块（`libotherHide.so` / `libsafeHide.so`）与麒麟内核不匹配时回退的 `libvhook.so` 在部分卸载分支中未被反注册。
2. **手工拷贝的系统服务单元与 `RefuseManualStop=yes` 约束**：`postinst` 通过 `cp -dr` 将多个 `.service` 拷入 `/lib/systemd/system/`（不属于 `dpkg` 文件列表，`dpkg --purge` 不会自动删除），且服务配置了 `RefuseManualStop=yes` 与 `Restart=on-failure`，原 `prerm` 注释了停止 `vupgrade` 的逻辑，或误删了安装目录内的源 `.service` 文件而非 `/lib/systemd/system/` 下的目标文件。
3. **桌面全局自启动与驱动附属产物**：`postinst` 手工拷入 `/etc/xdg/autostart/com.vrv.{cems,cemsuser}.desktop`（含 `X-UKUI-AutoRestart=true`）、`/etc/cems/`，以及内核模块加载脚本导出的 `/boot/proc.kallsyms.map`。
4. **策略运行时对系统原有文件的备份与改动**：例如软件管控生成的 `/usr/bin/dpkg.back`、防截屏生成的 `/usr/bin/mate-screenshot.bak`、打印审计生成的 `/etc/cups/cupsd.conf.bak`、IPv6 管控生成的 `/etc/default/.grub_bak/grub` 等。

### 2.2 为什么选择“静态 Go + 通用 Bash 双引擎 + tar.gz 双击套件”？

在确定工具交付形态时，我们对比了信创现场常见的四种方案：

| 候选形态 | 现场落地痛点 | 本项目取舍 |
| :--- | :--- | :--- |
| **裸发单个 `.sh` 脚本** | ① 通过飞书/微信/邮件传输后丢失 `+x` 执行权限，用户双击变成文本编辑器打开；<br>② 当 `/etc/ld.so.preload` 已悬空损坏时，`/bin/bash`、`awk`、`sed` 等动态链接程序自身每次启动都会被 `ld-linux.so` 报错干扰甚至异常。 | 不作为唯一主引擎，保留为内置兜底引擎 |
| **独立 `.deb` 卸载/修复包** | ① `dpkg` 存在全局排他锁，`.deb` 维护脚本运行期无法安全操作包数据库状态；<br>② 若终端 `dpkg` 本身处于异常或白名单管控状态，外部 `.deb` 根本无法安装。 | **明确排除** |
| **纯编译型二进制 (Go/C/Rust)** | `CGO_ENABLED=0` 静态二进制不受 `ld.so.preload` 影响；但在开启银河麒麟 **Kysec 执行控制 (`exectl`)** 的主机上，未做厂商签名的第三方 ELF 二进制会被内核拦截（`Permission denied`），且存在现场人员下错 `arm64`/`amd64` 架构包的可能。 | 作为**主力引擎**，但必须配兜底机制 |
| **本项目方案：`.tar.gz` 双击套件（静态 Go 主引擎 + Bash 备用引擎）** | `.tar.gz` 解压天然保留 `0755` 权限；正常与 `ld.so` 故障态下优先运行零依赖静态 Go 引擎，遇 Kysec 拦截或跨架构误传时自动无缝降级到系统签名的 `/bin/bash` 引擎。 | **最终采用** |

```mermaid
flowchart TD
    A["用户双击 .desktop / 双击运行.sh<br/>或终端执行命令"] --> B["lib/launcher.sh 启动器"]
    B --> C{"图形环境探测"}
    C -- "存在 DISPLAY/WAYLAND 且有 Zenity/KDialog" --> D["弹出图形化单选菜单<br/>1. 一键只读体检<br/>2. 导出诊断包到桌面<br/>3. 清理卸载后失效残留"]
    C -- "无图形弹窗或纯终端环境" --> E["自适应唤起桌面终端<br/>进入 TUI 数字交互菜单"]
    D --> F["唤起终端展示实时日志"]
    E --> F
    F --> G{"探测 bin/cems-doctor 可执行性"}
    G -- "正常可执行 (默认路径)" --> H["运行 CGO_ENABLED=0 纯静态 Go 引擎<br/>• 绕开 ld-linux.so 动态链接器干扰<br/>• 纯 Go 解析 /proc、dpkg status 与 preload"]
    G -- "Kysec exectl 拦截或架构不匹配" --> I["自动降级至 lib/fallback-bash.sh<br/>• 调用系统自带签名的 /bin/bash 完成任务"]
    H --> J["输出体检报告 / 桌面诊断包 / 备份并收尾"]
    I --> J
```

### 2.3 三层安全治理模型（非侵入边界 / 门禁自动收尾 / 高敏只读告警）

为确保工具在生产终端绝对安全、可审计、不引发次生故障，所有检测项严格按风险等级划分为三层处理策略：

```mermaid
flowchart LR
    subgraph L1["第一层：非侵入合规红线（绝不触碰）"]
        A1["在装客户端的 dpkg 维护脚本"]
        A2["运行中的客户端自保护与卸载校验"]
        A3["操作系统自带安全中心 (Kysec / UOS 安全中心)"]
    end
    subgraph L2["第二层：确定性失效资产（门禁通过后自动备份清理）"]
        B1["/etc/ld.so.preload 中目标已不存在的 CEMS 悬空行"]
        B2["/etc/ld.so.conf 中的失效 CEMS 路径"]
        B3["指向已卸载目录的残留 systemd / init.d 单元"]
        B4["指向已卸载目录的 /etc/xdg/autostart/*.desktop"]
        B5["遗留 /etc/cems 与 /boot/proc.kallsyms.map"]
    end
    subgraph L3["第三层：高敏系统变更（仅只读体检告警 + 人工复核）"]
        C1["/usr/bin/dpkg.back 包装痕迹"]
        C2["/usr/lib 与 /lib/*-linux-gnu 下的钩子 .so"]
        C3["运行态 iptables CEMS_EXCEPT_* 规则链"]
        C4["截图 / CUPS / Samba / GRUB 等 .bak 备份"]
    end
```

1. **严守合规红线**：本工具**绝不修改在装软件包的 `prerm` 等维护脚本，不绕过客户端自保护、内核模块或卸载授权码校验**。若体检发现客户端仍处于在装状态，工具会明确提示先通过管理端下发策略或使用官方卸载工具完成卸载。
2. **前置双门禁 + 全量备份 + 原子更新**：
   - `clean-orphans` 必须同时满足 **① `/var/lib/dpkg/status` 中包状态为 `not-installed`** 且 **② `/opt/apps/cn.com.vrv.cems` 已不存在或为空目录** 才会执行；
   - 任何删除或修改前，原文件统一完整备份至 `/var/backups/cems-orphan-clean-<时间戳>/`（目录权限 `0700`）；
   - 修改 `/etc/ld.so.preload` 时采用**同目录临时文件写入 + `fsync` + `rename` 原子替换**，仅移除目标文件已不存在的 `/opt/apps/cn.com.vrv.cems/*` 悬空行，100% 保留其他厂商的预加载配置与文件权限。
3. **高敏文件只读提示**：对于系统公共目录（`/usr/bin`、`/usr/lib`、`/etc/cups`、`/etc/default/grub`）中的历史策略备份文件，工具仅在体检报告中高亮列出并提示管理员人工比对恢复，绝不盲目自动覆盖系统关键文件。

### 2.4 桌面双击与跨终端兼容细节设计

- **中文桌面路径 URI 解码**：在银河麒麟与统信 UOS 上，用户常将工具解压到 `~/桌面/新建文件夹/`。XDG `.desktop` 规范传入的 `%k` 路径可能带有 `file://` 前缀及 UTF-8 百分号编码（如 `%E6%A1%8C%E9%9D%A2`）。`CEMS残留体检与收尾.desktop` 内置了零外部依赖的 URI 解码逻辑，确保任意含中文和空格的路径下双击均能准确定位工作目录。
- **多桌面终端参数适配**：银河麒麟 UKUI 默认的 `ukui-terminal -e` 仅接受单个命令字符串（直接传多参数易闪退），而 `mate-terminal --`、`gnome-terminal --`、`deepin-terminal -e` 参数格式各异。`launcher.sh` 按终端类型分别做了多参数传递与 `printf '%q'` 单字符串安全转义适配。
- **日志文件普通用户可读性**：通过 `sudo` 提权执行收尾后，启动器自动将日志归属交还给 `$SUDO_USER`（权限 `0644`），避免一线人员因 `root` 权限限制无法双击打开或回传日志文件。

---

## 三、检测与治理覆盖矩阵

| 检查类别 (`category`) | 具体检查目标 | `check` 模式 | `clean-orphans` 模式（仅限包已卸载后） |
| :--- | :--- | :---: | :--- |
| `package` | `/var/lib/dpkg/status` 中 `cn.com.vrv.cems` 状态与 `eflag`（含 `reinstreq` 异常标记） | 只读检测 | 作为前置门禁（非 `not-installed` 拒绝清理） |
| `process` | 路径含 `/opt/apps/cn.com.vrv.cems/` 或进程名为 `vpengine`、`vwatch`、`vupgrade`、`udiskCheck`、`commonback`、`cksrv`、`dlpsvr`、`gha`、`procrun` 的存活进程 | 只读检测 | 仅复检提示（不强杀未知运行进程） |
| `kernel_module` | `/proc/modules` 中驻留的 `vsec`、`cemsker` 内核模块及引用计数 | 只读检测 | 提示清理配置后由管理员择机重启释放 |
| `ld_preload` | `/etc/ld.so.preload` 中 9 类已知 `.so`（`libvhook`、`libcliphook`、`libinject`、`libmailhook`、`libuebahook`、`libfileophook`、`librnhook`、`libotherHide`、`libsafeHide`）及悬空状态 | 只读检测 | **自动备份并原子剔除**目标已不存在的 `/opt/apps/cn.com.vrv.cems/*` 悬空行 + `ldconfig` |
| `ld_conf` | `/etc/ld.so.conf` 中残留的 `/opt/apps/cn.com.vrv.cems` 库搜索路径 | 只读检测 | **自动备份并剔除**失效路径 + `ldconfig` |
| `hook_library` | `/usr/lib/` 与 `/lib/<arch>-linux-gnu/` 下遗留的钩子 `.so` 及 `libbackupFile.so` | 高亮告警 | 仅告警人工确认（确认未预加载后再移除） |
| `systemd_unit` / `sysv_init` | `cems`、`vwatch`、`vupgrade`、`vsec`、`cemsker`、`VRVydccUDISKCHECK`、`com.vrv.ydccUDiskCheck`、`procrun`、`gha` 服务运行态、单元文件及 `/etc/init.d/cems` | 只读检测 | **自动备份并移除**指向已卸载目录的失效单元文件 + `daemon-reload` + `reset-failed` |
| `autostart` | `/etc/xdg/autostart/` 下指向已卸载目录的 `com.vrv.*.desktop` 与 `watermark.desktop` | 只读检测 | **自动备份并移除**失效自启动文件 |
| `filesystem` | `/opt/apps/cn.com.vrv.cems`、`/etc/cems`、`/boot/proc.kallsyms.map`、`/etc/vrv/sys.conf`、`/var/vrv`、`/var/log/vrv` 等 | 只读检测 | **自动备份并清理** `/etc/cems`、`/boot/proc.kallsyms.map` 及空主目录 |
| `dpkg_wrapper` | `/usr/bin/dpkg` ELF 魔数校验及 `/usr/bin/dpkg.back`、`/usr/bin/dpkg.sh` 包装痕迹 | 高危告警 | 仅告警人工校验 ELF 完整性后恢复 |
| `firewall` | 运行态 `iptables` / `ip6tables` 中的 `CEMS_EXCEPT_IN` / `CEMS_EXCEPT_OUT` 链（需 `root`） | 只读检测 | 仅提示核查或重启释放 |
| `policy_backup` | `mate-screenshot.bak`、`zenity.bak`、`cupsd.conf.bak`、`smb.conf_cems_back`、`.grub_bak/grub`、`.sysctl_bak/sysctl.conf`、`baseline_recover/recover.conf` | 只读提示 | 仅提示管理员核对原系统功能 |

---

## 四、快速上手（桌面双击模式）

### 1. 下载对应架构的双击发行包

前往 [GitHub Releases](https://github.com/kevinjameshero87-stack/cems-residual-toolkit/releases) 下载对应终端 CPU 架构的 `.tar.gz` 压缩包：

| 发行包文件名 | 目标架构 (`uname -m`) | 适用典型处理器平台 |
| :--- | :--- | :--- |
| `cems-residual-toolkit-v1.0.0-linux-arm64.tar.gz` | `aarch64` (`arm64`) | 鲲鹏 (Kunpeng)、飞腾 (Phytium)、华为麒麟 (Kirin 990 / 9006C) |
| `cems-residual-toolkit-v1.0.0-linux-amd64.tar.gz` | `x86_64` (`amd64`) | 海光 (Hygon)、兆芯 (Zhaoxin)、Intel、AMD |

> **注意**：请直接将 `.tar.gz` 原包拷贝至目标终端后解压（保留 `0755` 可执行权限），不要在 Windows/其他电脑解压后再通过聊天软件单传脚本文件。

### 2. 解压并双击运行

1. 在压缩包上右键选择 **“解压到此处”**（或执行 `tar -xzf cems-residual-toolkit-*.tar.gz`）。
2. 打开解压后的文件夹，双击 **`CEMS残留体检与收尾.desktop`** 或 **`双击运行.sh`**（若系统文件管理器询问打开方式，点击 **“运行”** 或 **“在终端中运行”**）。
3. 在弹出的菜单中按需选择功能：
   - **一键只读全面体检**：不改动任何文件，在终端直接展示完整体检结果并保存 `.log` 日志；
   - **一键体检并导出 `.tar.gz` 诊断包到桌面**：自动在当前用户桌面（`~/桌面/` 或 `~/Desktop/`）生成 `cems-diagnostic-<主机名>-<时间戳>.tar.gz`；
   - **清理已卸载后的失效残留**：提示输入系统管理员密码，自动完成备份、失效项清理与清理后二次复检。

---

## 五、命令行与批量运维用法 (CLI)

在 SSH 远程终端、无图形服务器或 Ansible 批量运维场景下，可直接调用 `bin/cems-doctor`：

```bash
# 1. 纯只读全面体检（输出人类可读中文报告）
./bin/cems-doctor check

# 2. 纯只读全面体检（输出结构化 JSON，适合自动化巡检平台解析）
./bin/cems-doctor check --json

# 3. 针对挂载在其它路径的离线系统根分区镜像做只读体检
./bin/cems-doctor check --root /mnt/sysroot

# 4. 导出诊断压缩包至指定目录（默认输出到当前登录用户桌面）
./bin/cems-doctor export-bundle --out-dir /tmp

# 5. 清理已卸载后的悬空预加载项、失效服务单元与自启动残留（需 root 权限）
sudo ./bin/cems-doctor clean-orphans

# 6. 以 JSON 格式输出清理动作清单、备份路径及复检报告
sudo ./bin/cems-doctor clean-orphans --json
```

### 退出状态码规范

| 退出码 | 语义说明 |
| :---: | :--- |
| `0` | 环境干净：软件包为 `not-installed` 且未检出任何已知残留（或收尾清理后复检完全干净） |
| `1` | 运行异常或门禁拦截：如参数错误、缺少 `root` 权限、或软件包尚未卸载时调用了 `clean-orphans` |
| `2` | 检出待关注项：存在残留配置、存活进程或需人工复核的历史备份文件（详见输出列表） |

---

## 六、从源码构建与自动化发版

本项目基于 Go 标准库实现，**零第三方依赖**（无需联网下载外部 Go Module），在安装有 Go `1.22+`、Bash 与 `tar` 的 Linux 或 macOS 主机上均可一键交叉编译：

```bash
# 1. 运行全部 Shell 语法校验与 Go 端到端单元测试
make test

# 2. 仅交叉编译 linux/arm64 与 linux/amd64 静态二进制到 bin/
make build

# 3. 完整打包双架构双击套件 (.tar.gz) 并生成 dist/SHA256SUMS.txt
make package VERSION=1.0.0
```

完整性校验：

```bash
cd dist && sha256sum -c SHA256SUMS.txt
```

仓库已内置 GitHub Actions 流水线（[`.github/workflows/release.yml`](.github/workflows/release.yml)）：每次推送 `v*` 标签（如 `git tag v1.0.1 && git push origin v1.0.1`）会自动在云端执行测试、构建双架构压缩包并发布 GitHub Release。

---

## 七、仓库目录结构

```text
cems-residual-toolkit/
├── .github/
│   └── workflows/
│       └── release.yml                 # GitHub Actions 自动测试与 Tag 发版工作流
├── cmd/
│   └── cems-doctor/
│       └── main.go                     # CGO_ENABLED=0 纯静态 Go CLI 入口
├── internal/
│   └── doctor/
│       ├── types.go                    # 9 类预加载库 / 9 类服务单元规则清单与数据结构
│       ├── scanner.go                  # 纯 Go 进程 / 内核模块 / ld.so.preload / 服务扫描器
│       ├── cleaner.go                  # 双重前置门禁、全量备份与原子更新清理器
│       ├── report.go                   # 中文文本 / JSON 报告渲染与 .tar.gz 诊断包导出器
│       └── cleaner_test.go             # 覆盖状态解析、门禁拦截与端到端清理的单元测试
├── packaging/
│   ├── CEMS残留体检与收尾.desktop      # XDG 标准桌面启动器（内置中文路径 %k URI 解码）
│   ├── 双击运行.sh                     # 根目录脚本双击入口
│   ├── launcher.sh                     # GUI (Zenity/KDialog) + TUI 自适应前端与双引擎调度器
│   ├── fallback-bash.sh                # 面向 Kysec 执控环境与跨架构容错的纯 Bash 备用引擎
│   └── 使用说明.txt                    # 随发行包附带的离线简明操作说明
├── scripts/
│   └── package.sh                      # 跨平台可复现打包脚本（统一 root:root 归档属主与 SHA256）
├── Makefile                            # 标准化构建目标 (test / build / package / clean)
├── go.mod                              # Go 模块定义（零外部依赖）
├── LICENSE                             # MIT 开源许可证
└── README.md                           # 项目中文总文档
```

---

## 八、常见问题 (FAQ)

**Q1：客户端目前还在装，但疑似损坏无法正常打开卸载界面，可以直接跑 `clean-orphans` 吗？**  
不可以。`clean-orphans` 仅负责**包已卸载后**的悬空残留收尾。若客户端仍在装，请先运行 `./bin/cems-doctor export-bundle` 导出诊断包定位具体异常原因，并通过管理端下发策略关闭保护或配合官方渠道完成包卸载后，再用本工具收尾。

**Q2：为什么工具检测到 `/usr/lib/libbackupFile.so` 或 `/lib/aarch64-linux-gnu/librnhook.so` 时只告警而不自动删除？**  
因为系统公共库目录（`/usr/lib`、`/lib/*-linux-gnu`）下的 `.so` 若仍被 `/etc/ld.so.preload` 或运行中进程引用，直接删除正在被预加载的目标文件会立刻触发全局 `ERROR: ld.so` 告警。工具遵循最小风险原则，将其列为 `[HIGH][hook_library]` 告警项，提醒管理员先确认 `/etc/ld.so.preload` 中已无对应引用后再安全备份移除。

**Q3：误操作执行了 `clean-orphans` 如何回滚？**  
每次运行 `clean-orphans` 均会在终端和日志开头打印备份目录路径：`/var/backups/cems-orphan-clean-<YYYYMMDD-HHMMSS>/`，其中完整保留了修改前的 `ld.so.preload.bak`、`ld.so.conf.bak`、`systemd/`、`autostart/` 与 `etc_cems/`，管理员可直接拷回对应位置并执行 `systemctl daemon-reload && ldconfig` 回滚。

---

## 九、开源许可

本项目基于 [MIT License](LICENSE) 许可开源。
