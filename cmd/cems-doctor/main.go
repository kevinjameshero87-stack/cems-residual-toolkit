package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/kevinjameshero87-stack/cems-residual-toolkit/internal/doctor"
)

func usage() {
	fmt.Fprintf(os.Stderr, `cems-doctor v%s — 北信源 CEMS 客户端卸载后残留体检与失效配置收尾工具 (CGO_ENABLED=0 静态二进制)

用法:
  cems-doctor check [--json]                    只读全面体检软件包状态、进程、内核模块、预加载库、服务与自启动残留
  cems-doctor clean-orphans [--json]            仅在软件包已卸载 (not-installed) 后，自动备份并清理悬空预加载项、失效服务与自启动项 (需 root)
  cems-doctor export-bundle [--out-dir <目录>]  导出包含体检报告与配置快照的 .tar.gz 诊断压缩包
  cems-doctor version                           输出版本号

退出码:
  0  未发现残留 / 操作完成且复检无残留
  1  参数错误、运行条件不满足或执行异常
  2  体检发现待关注或需人工复核的残留项
`, doctor.Version)
}

func defaultDesktopDir() string {
	home := os.Getenv("HOME")
	if sudoUser := os.Getenv("SUDO_USER"); sudoUser != "" && sudoUser != "root" {
		candidate := filepath.Join("/home", sudoUser)
		if fi, err := os.Stat(candidate); err == nil && fi.IsDir() {
			home = candidate
		}
	}
	if home != "" {
		for _, sub := range []string{"桌面", "Desktop"} {
			d := filepath.Join(home, sub)
			if fi, err := os.Stat(d); err == nil && fi.IsDir() {
				return d
			}
		}
		return home
	}
	return "/tmp"
}

func main() {
	if len(os.Args) < 2 {
		runCheck(false, "/")
		return
	}

	sub := os.Args[1]
	switch sub {
	case "version", "--version", "-v":
		fmt.Printf("cems-doctor v%s\n", doctor.Version)
		return
	case "help", "--help", "-h":
		usage()
		return
	case "check", "--check":
		fs := flag.NewFlagSet("check", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "以 JSON 格式输出报告")
		rootDir := fs.String("root", "/", "指定扫描根目录（用于离线镜像检测）")
		_ = fs.Parse(os.Args[2:])
		runCheck(*asJSON, *rootDir)
	case "clean-orphans", "--clean-orphans":
		fs := flag.NewFlagSet("clean-orphans", flag.ExitOnError)
		asJSON := fs.Bool("json", false, "以 JSON 格式输出清理结果")
		rootDir := fs.String("root", "/", "指定根目录")
		_ = fs.Parse(os.Args[2:])
		runClean(*asJSON, *rootDir)
	case "export-bundle", "--export-bundle":
		fs := flag.NewFlagSet("export-bundle", flag.ExitOnError)
		outDir := fs.String("out-dir", defaultDesktopDir(), "诊断压缩包输出目录")
		rootDir := fs.String("root", "/", "指定扫描根目录")
		_ = fs.Parse(os.Args[2:])
		runExport(*outDir, *rootDir)
	default:
		fmt.Fprintf(os.Stderr, "未知子命令: %s\n\n", sub)
		usage()
		os.Exit(1)
	}
}

func runCheck(asJSON bool, rootDir string) {
	rep := doctor.NewScanner(rootDir, rootDir == "/").Scan()
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		fmt.Print(doctor.FormatTextReport(rep))
	}
	if !rep.Clean {
		os.Exit(2)
	}
}

func runClean(asJSON bool, rootDir string) {
	if rootDir == "/" && os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "错误：执行 clean-orphans 需要管理员权限（root），请通过 sudo 或 pkexec 运行。")
		os.Exit(1)
	}
	res, err := doctor.NewCleaner(rootDir, rootDir == "/").CleanOrphans()
	if err != nil {
		fmt.Fprintf(os.Stderr, "收尾中止：%v\n", err)
		os.Exit(1)
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		fmt.Print(doctor.FormatCleanupText(res))
	}
	if !res.PostReport.Clean {
		os.Exit(2)
	}
}

func runExport(outDir, rootDir string) {
	rep := doctor.NewScanner(rootDir, rootDir == "/").Scan()
	fmt.Print(doctor.FormatTextReport(rep))
	bundlePath, err := doctor.ExportDiagnosticBundle(rep, outDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "导出诊断包失败：%v\n", err)
		os.Exit(1)
	}
	fmt.Printf("\n[已导出] 诊断压缩包已保存至：%s\n", bundlePath)
}
