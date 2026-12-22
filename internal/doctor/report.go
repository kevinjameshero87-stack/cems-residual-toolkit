package doctor

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func FormatTextReport(rep Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "============================================================\n")
	fmt.Fprintf(&b, " CEMS 客户端状态与残留体检报告 (cems-doctor v%s)\n", rep.ToolVersion)
	fmt.Fprintf(&b, "============================================================\n")
	fmt.Fprintf(&b, "检测时间 : %s\n", rep.Timestamp)
	fmt.Fprintf(&b, "主机名称 : %s\n", rep.Hostname)
	fmt.Fprintf(&b, "系统环境 : %s | Kernel %s | %s\n", rep.OSPrettyName, rep.Kernel, rep.Arch)
	fmt.Fprintf(&b, "运行权限 : root=%v\n", rep.RunningAsRoot)
	fmt.Fprintf(&b, "包名状态 : %s -> %s (eflag: %s", rep.Package.Name, rep.Package.Status, rep.Package.ErrorFlag)
	if rep.Package.Version != "" {
		fmt.Fprintf(&b, ", version: %s", rep.Package.Version)
	}
	fmt.Fprintf(&b, ")\n")
	fmt.Fprintf(&b, "------------------------------------------------------------\n")

	if len(rep.Findings) == 0 {
		fmt.Fprintf(&b, "[通过] 未发现任何已知 CEMS 关联进程、钩子、服务单元或配置残留。\n")
	} else {
		fmt.Fprintf(&b, "共发现 %d 项待关注条目：\n\n", len(rep.Findings))
		for i, f := range rep.Findings {
			tag := ""
			if f.OrphanCleanable {
				tag = " [可由 clean-orphans 自动清理]"
			}
			fmt.Fprintf(&b, "%2d. [%s][%s] %s%s\n", i+1, f.Severity, f.Category, f.Summary, tag)
			if f.Path != "" {
				fmt.Fprintf(&b, "    路径: %s\n", f.Path)
			}
			if f.Detail != "" {
				fmt.Fprintf(&b, "    说明: %s\n", f.Detail)
			}
		}
	}
	fmt.Fprintf(&b, "============================================================\n")
	return b.String()
}

func FormatCleanupText(res *CleanupResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "============================================================\n")
	fmt.Fprintf(&b, " CEMS 卸载后失效残留收尾结果\n")
	fmt.Fprintf(&b, "============================================================\n")
	fmt.Fprintf(&b, "备份目录 : %s\n", res.BackupDir)
	if len(res.Actions) == 0 {
		fmt.Fprintf(&b, "执行动作 : 未发现需要自动清理的悬空残留项。\n")
	} else {
		fmt.Fprintf(&b, "执行动作 : 共清理 %d 项失效配置：\n", len(res.Actions))
		for i, act := range res.Actions {
			fmt.Fprintf(&b, "  %2d. [%s] %s (备份: %s)\n", i+1, act.Action, act.Target, act.BackupPath)
		}
	}
	fmt.Fprintf(&b, "\n收尾后复检结果：\n")
	b.WriteString(FormatTextReport(res.PostReport))
	return b.String()
}

// ExportDiagnosticBundle 导出包含文本报告、JSON 报告及非敏感系统版本信息的 .tar.gz 诊断压缩包
func ExportDiagnosticBundle(rep Report, outDir string) (string, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	host := rep.Hostname
	if host == "" {
		host = "host"
	}
	bundleName := fmt.Sprintf("cems-diagnostic-%s-%s.tar.gz", host, time.Now().Format("20060102-150405"))
	bundlePath := filepath.Join(outDir, bundleName)

	outFile, err := os.OpenFile(bundlePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	defer outFile.Close()

	gz := gzip.NewWriter(outFile)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()

	txtBytes := []byte(FormatTextReport(rep))
	if err := writeTarBytes(tw, "report.txt", txtBytes); err != nil {
		return "", err
	}

	jsonBytes, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writeTarBytes(tw, "report.json", append(jsonBytes, '\n')); err != nil {
		return "", err
	}

	for _, sysFile := range []string{"/etc/os-release", "/etc/ld.so.preload", "/etc/ld.so.conf"} {
		if data, err := os.ReadFile(sysFile); err == nil {
			entryName := "snapshots/" + strings.ReplaceAll(strings.TrimPrefix(sysFile, "/"), "/", "_")
			_ = writeTarBytes(tw, entryName, data)
		}
	}

	return bundlePath, nil
}

func writeTarBytes(tw *tar.Writer, name string, content []byte) error {
	hdr := &tar.Header{
		Name:    name,
		Mode:    0o644,
		Size:    int64(len(content)),
		ModTime: time.Now(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := io.Copy(tw, strings.NewReader(string(content)))
	return err
}
