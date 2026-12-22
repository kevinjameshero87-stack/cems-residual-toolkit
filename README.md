# CEMS Residual Toolkit (`cems-doctor`)

面向**银河麒麟 (Kylin V10 / V4)** 与**统信 UOS (V20)** 等 Linux 终端的 `cn.com.vrv.cems` 客户端**卸载后残留体检与失效配置收尾工具套件**。同时提供桌面用户开箱即用的 `.tar.gz` 双击交互套件与供运维自动化编排（Ansible / SSH）调用的 `CGO_ENABLED=0` 零依赖静态 CLI。

---

## 背景与解决的问题

在信创桌面环境中，`cn.com.vrv.cems` 客户端即使完成了软件包卸载，仍常因原维护脚本中的硬编码旧路径或未托管拷贝文件，在系统中遗留以下隐患：

1. **动态链接器悬空预加载 (`ERROR: ld.so`)**：`/etc/ld.so.preload` 或 `/etc/ld.so.conf` 残留已删除路径（如 `libvhook.so`）或系统库目录下的钩子文件（`librnhook.so`、`libotherHide.so`、`libsafeHide.so`、`libfileophook.so`、`libbackupFile.so`、`libinject.so`、`libmailhook.so` 等）。
2. **遗留 systemd 单元与后台进程**：`postinst` 手工拷贝至 `/lib/systemd/system/` 的 6~9 个 `.service` 单元（含 `RefuseManualStop=yes` 与 `Restart=on-failure`）及 `vupgrade`、`udiskCheck` 等进程未被原卸载流程完整回收。
3. **全局桌面自启动与配置残留**：`/etc/xdg/autostart/com.vrv.{cems,cemsuser}.desktop`（含 `X-UKUI-AutoRestart=true`）、`/etc/cems/`、`/boot/proc.kallsyms.map` 等遗留项。
4. **策略改动痕迹不可见**：历史策略留下的 `/usr/bin/dpkg.back`、`iptables` 自定义链 `CEMS_EXCEPT_IN/OUT`、以及 `.bak` 系统配置备份缺乏统一体检手段。

---

## 核心特性与架构设计

### 1. 静态 Go + 通用 Bash 双引擎互补架构

```text
双击 .desktop / 双击运行.sh
        │
        ▼
  lib/launcher.sh (Zenity / KDialog 图形选单 + 多桌面终端自适应唤起)
        │
        ├── 优先调用 ──► bin/cems-doctor (CGO_ENABLED=0 纯静态 Go 二进制)
        │                • 不依赖 /lib/ld-linux-*.so，即使 /etc/ld.so.preload 悬空损坏也零报错稳定运行
        │                • 纯 Go 直接解析 /var/lib/dpkg/status、/proc 与预加载配置
        │
        └── 自动降级 ──► lib/fallback-bash.sh (走系统签名的 /bin/bash)
                         • 当开启银河麒麟 Kysec 严格未签名二进制执控 (exectl) 或误选架构包时无缝接管
```

### 2. 严格的安全边界

- **非侵入合规原则**：工具**不修改在装客户端的 `dpkg` 维护脚本，不绕过客户端自保护或卸载授权校验**。若客户端仍处于在装状态，请先通过管理端下发策略关闭保护或使用官方卸载码完成卸载。
- **不误伤系统与其他厂商组件**：清理 `/etc/ld.so.preload` 时仅逐行剔除**指向 `/opt/apps/cn.com.vrv.cems/*` 且磁盘目标已不存在的悬空行**，绝不粗暴删除整个 `/etc/ld.so.preload`，不关闭操作系统自带安全功能，不自动重启。
- **全量可回滚备份**：`clean-orphans` 修改或移除任何失效单元前，自动备份至 `/var/backups/cems-orphan-clean-<timestamp>/`（权限 `0700`）。

---

## 快速开始（现场桌面双击使用）

### 1. 选择对应架构发行包

| 发行包文件名 | 目标架构 (`uname -m`) | 适用典型处理器平台 |
| :--- | :--- | :--- |
| `cems-residual-toolkit-v1.0.0-linux-arm64.tar.gz` | `aarch64` (`arm64`) | 鲲鹏 (Kunpeng)、飞腾 (Phytium)、华为麒麟 (Kirin 990 / 9006C) |
| `cems-residual-toolkit-v1.0.0-linux-amd64.tar.gz` | `x86_64` (`amd64`) | 海光 (Hygon)、兆芯 (Zhaoxin)、Intel、AMD |

> **提示**：务必使用 `.tar.gz` 原包在目标电脑上解压（保留 `0755` 可执行权限），避免单独通过即时通讯工具裸传 `.sh` 导致执行权限丢失。

### 2. 双击运行

1. 右键点击 `.tar.gz` 压缩包，选择 **“解压到此处”**。
2. 进入解压目录，双击 **`CEMS残留体检与收尾.desktop`** 或 **`双击运行.sh`**（如弹出提示框，点击 **“运行”** 或 **“在终端中运行”**）。
3. 在弹出的图形菜单中按需选择：
   - **一键只读全面体检**：零修改排查全部残留并生成日志；
   - **一键体检并导出 `.tar.gz` 诊断包到桌面**：自动打包体检报告与关键配置快照至 `~/桌面/`，便于回传分析；
   - **清理已卸载后的失效残留**：仅在软件包已是 `not-installed` 状态后执行，输入管理员密码后自动完成备份、清理与复检。

---

## 命令行与自动化运维用法 (CLI)

可直接在 SSH 终端或 Ansible 剧本中调用静态二进制 `./bin/cems-doctor`：

```bash
# 1. 纯只读全面体检（人类可读报告）
./bin/cems-doctor check

# 2. 纯只读全面体检（输出结构化 JSON，适合批量巡检采集）
./bin/cems-doctor check --json

# 3. 导出诊断压缩包到指定目录（默认导出至当前用户桌面）
./bin/cems-doctor export-bundle --out-dir /tmp

# 4. 清理已卸载后的悬空配置与失效服务单元（需 root 权限）
sudo ./bin/cems-doctor clean-orphans
```

### 退出状态码约定

| 退出码 | 含义 |
| :---: | :--- |
| `0` | 未发现任何已知关联残留（或收尾清理后复检完全干净） |
| `1` | 参数错误、权限不足或前置安全条件不满足（例如软件包尚未卸载时调用 `clean-orphans`） |
| `2` | 体检发现仍存在待关注或需人工复核的项目（详见报告列表） |

---

## 从源码构建与测试

环境要求：Go `1.22+`、Bash、`tar`。支持在 Linux 或 macOS 上一键交叉编译双架构发行包。

```bash
# 运行 Shell 语法检查与 Go 单元测试
make test

# 构建 linux/arm64 与 linux/amd64 双架构双击发行包及 SHA256SUMS.txt
make package VERSION=1.0.0
```

构建完成后产物位于 `dist/` 目录，可在 Linux 终端执行以下命令校验完整性：

```bash
cd dist && sha256sum -c SHA256SUMS.txt
```

---

## 仓库目录结构

```text
cems-residual-toolkit/
├── .github/workflows/release.yml   # GitHub Actions CI 测试与 Tag 自动发版流水线
├── cmd/cems-doctor/main.go         # 纯静态 Go CLI 入口
├── internal/doctor/
│   ├── types.go                    # 诊断规则清单与报告数据结构
│   ├── scanner.go                  # 纯 Go 进程 / 内核模块 / ld.so.preload / 服务扫描器
│   ├── cleaner.go                  # 带前置门禁与原子备份的失效残留清理器
│   ├── report.go                   # 文本 / JSON 报告格式化与诊断包导出器
│   └── cleaner_test.go             # 端到端单元测试
├── packaging/
│   ├── CEMS残留体检与收尾.desktop    # XDG 标准桌面双击启动器（支持中文路径 URI 解码）
│   ├── 双击运行.sh                   # 根目录脚本双击入口
│   ├── launcher.sh                 # GUI (Zenity/KDialog) + TUI 自适应前端与双引擎调度器
│   ├── fallback-bash.sh            # Kysec 执控 / 跨架构兜底纯 Bash 引擎
│   └── 使用说明.txt                  # 随包附带的离线简明操作指南
├── scripts/package.sh              # 可复现跨平台打包与 SHA256 生成脚本
├── Makefile
├── LICENSE                         # MIT License
└── README.md
```

---

## 开源许可

本项目采用 [MIT License](LICENSE) 开源发布。
