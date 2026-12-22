package doctor

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Scanner struct {
	RootDir    string
	RunExternal bool
}

func NewScanner(rootDir string, runExternal bool) *Scanner {
	if rootDir == "" {
		rootDir = "/"
	}
	return &Scanner{
		RootDir:     rootDir,
		RunExternal: runExternal,
	}
}

func (s *Scanner) hostPath(rel string) string {
	return filepath.Join(s.RootDir, strings.TrimPrefix(rel, "/"))
}

func (s *Scanner) Scan() Report {
	hostname, _ := os.Hostname()
	rep := Report{
		ToolVersion:   Version,
		Timestamp:     time.Now().Format(time.RFC3339),
		Hostname:      hostname,
		OSPrettyName:  s.readOSPrettyName(),
		Kernel:        s.readKernelRelease(),
		Arch:          runtime.GOARCH,
		RunningAsRoot: os.Geteuid() == 0,
		Findings:      []Finding{},
	}

	rep.Package = ParseDpkgStatusFile(s.hostPath("/var/lib/dpkg/status"), TargetPackage)
	pkgUninstalled := rep.Package.Status == "not-installed"
	appDirRemoved := !s.nonEmptyDirExists(TargetAppDir)

	if !pkgUninstalled {
		sev := SeverityWarning
		if rep.Package.ErrorFlag != "" && rep.Package.ErrorFlag != "ok" {
			sev = SeverityHigh
		}
		rep.Findings = append(rep.Findings, Finding{
			Category: "package",
			Severity: sev,
			Path:     "/var/lib/dpkg/status",
			Summary:  fmt.Sprintf("软件包 %s 当前处于 %s 状态（eflag=%s）", TargetPackage, rep.Package.Status, rep.Package.ErrorFlag),
			Detail:   "客户端尚未完成标准卸载，请先通过管理端关闭保护策略或使用官方卸载工具卸载。",
		})
	}

	s.scanProcesses(&rep)
	s.scanKernelModules(&rep)
	s.scanPreload(&rep, pkgUninstalled)
	s.scanLdSoConf(&rep, pkgUninstalled && appDirRemoved)
	s.scanSystemHookLibraries(&rep)
	s.scanSystemdAndInit(&rep, pkgUninstalled && appDirRemoved)
	s.scanAutostart(&rep, pkgUninstalled && appDirRemoved)
	s.scanFilesystemResiduals(&rep, pkgUninstalled && appDirRemoved)
	s.scanDpkgWrapper(&rep)
	s.scanPolicyBackups(&rep)
	s.scanFirewallChains(&rep)

	rep.Clean = pkgUninstalled && len(rep.Findings) == 0
	return rep
}

func ParseDpkgStatusFile(statusFile, pkgName string) PackageStatus {
	res := PackageStatus{
		Name:      pkgName,
		Status:    "not-installed",
		ErrorFlag: "ok",
	}
	f, err := os.Open(statusFile)
	if err != nil {
		return res
	}
	defer f.Close()

	var curPkg, curStatus, curVer string
	flush := func() bool {
		if curPkg == pkgName {
			fields := strings.Fields(curStatus)
			if len(fields) >= 3 {
				res.ErrorFlag = fields[1]
				res.Status = fields[2]
			} else if len(fields) > 0 {
				res.Status = fields[len(fields)-1]
			}
			res.Version = curVer
			return true
		}
		curPkg, curStatus, curVer = "", "", ""
		return false
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			if flush() {
				return res
			}
			continue
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			v = strings.TrimSpace(v)
			switch k {
			case "Package":
				curPkg = v
			case "Status":
				curStatus = v
			case "Version":
				curVer = v
			}
		}
	}
	flush()
	return res
}

func (s *Scanner) readOSPrettyName() string {
	data, err := os.ReadFile(s.hostPath("/etc/os-release"))
	if err != nil {
		return runtime.GOOS
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			val := strings.TrimPrefix(line, "PRETTY_NAME=")
			return strings.Trim(val, `"'`)
		}
	}
	return runtime.GOOS
}

func (s *Scanner) readKernelRelease() string {
	if data, err := os.ReadFile(s.hostPath("/proc/sys/kernel/osrelease")); err == nil {
		return strings.TrimSpace(string(data))
	}
	return "unknown"
}

func (s *Scanner) nonEmptyDirExists(rel string) bool {
	p := s.hostPath(rel)
	entries, err := os.ReadDir(p)
	if err != nil {
		return false
	}
	return len(entries) > 0
}

func (s *Scanner) scanProcesses(rep *Report) {
	procDir := s.hostPath("/proc")
	entries, err := os.ReadDir(procDir)
	if err != nil {
		return
	}
	selfPID := os.Getpid()
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(ent.Name())
		if err != nil || pid == selfPID {
			continue
		}
		pidDir := filepath.Join(procDir, ent.Name())
		commBytes, _ := os.ReadFile(filepath.Join(pidDir, "comm"))
		comm := strings.TrimSpace(string(commBytes))
		cmdBytes, _ := os.ReadFile(filepath.Join(pidDir, "cmdline"))
		cmdline := strings.TrimSpace(strings.ReplaceAll(string(cmdBytes), "\x00", " "))
		exe, _ := os.Readlink(filepath.Join(pidDir, "exe"))

		matched := false
		if strings.Contains(exe, TargetAppDir+"/") || strings.Contains(cmdline, TargetAppDir+"/") {
			matched = true
		} else if KnownDaemonNames[comm] {
			matched = true
		}
		if matched {
			detail := fmt.Sprintf("PID=%d comm=%s cmd=%s", pid, comm, cmdline)
			if exe != "" {
				detail += fmt.Sprintf(" exe=%s", exe)
			}
			rep.Findings = append(rep.Findings, Finding{
				Category: "process",
				Severity: SeverityHigh,
				Path:     fmt.Sprintf("/proc/%d", pid),
				Summary:  fmt.Sprintf("发现仍在运行的关联进程：%s (PID %d)", comm, pid),
				Detail:   detail,
			})
		}
	}
}

func (s *Scanner) scanKernelModules(rep *Report) {
	data, err := os.ReadFile(s.hostPath("/proc/modules"))
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && (fields[0] == "vsec" || fields[0] == "cemsker") {
			rep.Findings = append(rep.Findings, Finding{
				Category: "kernel_module",
				Severity: SeverityHigh,
				Path:     "/proc/modules",
				Summary:  fmt.Sprintf("内核模块 %s 仍驻留内存（引用计数：%s）", fields[0], fields[2]),
				Detail:   "若软件包与服务已清理完毕，重启系统后该内核模块将不再加载。",
			})
		}
	}
}

func isCemsPreloadToken(tok string) bool {
	if strings.HasPrefix(tok, TargetAppDir+"/") {
		return true
	}
	base := filepath.Base(tok)
	for _, lib := range KnownPreloadLibraries {
		if base == lib {
			return true
		}
	}
	return false
}

func (s *Scanner) scanPreload(rep *Report, pkgUninstalled bool) {
	preloadPath := s.hostPath("/etc/ld.so.preload")
	data, err := os.ReadFile(preloadPath)
	if err != nil {
		if !os.IsNotExist(err) {
			rep.Findings = append(rep.Findings, Finding{
				Category: "ld_preload",
				Severity: SeverityWarning,
				Path:     "/etc/ld.so.preload",
				Summary:  "无法读取 /etc/ld.so.preload（建议使用 root 权限复核）",
				Detail:   err.Error(),
			})
		}
		return
	}

	lines := strings.Split(string(data), "\n")
	for idx, raw := range lines {
		code := raw
		if i := strings.Index(code, "#"); i >= 0 {
			code = code[:i]
		}
		for _, tok := range strings.Fields(code) {
			if !isCemsPreloadToken(tok) {
				continue
			}
			targetExists := true
			if strings.HasPrefix(tok, "/") {
				if _, err := os.Stat(s.hostPath(tok)); os.IsNotExist(err) {
					targetExists = false
				}
			}
			cleanable := pkgUninstalled && strings.HasPrefix(tok, TargetAppDir+"/") && !targetExists
			summary := fmt.Sprintf("/etc/ld.so.preload 第 %d 行存在关联预加载库：%s", idx+1, tok)
			detail := "目标动态库仍存在于磁盘，正被动态链接器全局注入。"
			if !targetExists {
				summary = fmt.Sprintf("/etc/ld.so.preload 第 %d 行存在悬空失效预加载库：%s", idx+1, tok)
				detail = "目标 .so 文件已不存在，会导致系统所有动态链接程序报 ERROR: ld.so 错误！"
			}
			rep.Findings = append(rep.Findings, Finding{
				Category:        "ld_preload",
				Severity:        SeverityHigh,
				Path:            "/etc/ld.so.preload",
				Summary:         summary,
				Detail:          detail,
				OrphanCleanable: cleanable,
			})
		}
	}
}

func (s *Scanner) scanLdSoConf(rep *Report, canClean bool) {
	p := s.hostPath("/etc/ld.so.conf")
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	for idx, line := range strings.Split(string(data), "\n") {
		code := line
		if i := strings.Index(code, "#"); i >= 0 {
			code = code[:i]
		}
		if strings.Contains(code, TargetAppDir) {
			rep.Findings = append(rep.Findings, Finding{
				Category:        "ld_conf",
				Severity:        SeverityWarning,
				Path:            "/etc/ld.so.conf",
				Summary:         fmt.Sprintf("/etc/ld.so.conf 第 %d 行仍引用 %s", idx+1, strings.TrimSpace(code)),
				OrphanCleanable: canClean,
			})
		}
	}
}

func (s *Scanner) scanSystemHookLibraries(rep *Report) {
	for _, rel := range KnownSystemHookPaths {
		if _, err := os.Lstat(s.hostPath(rel)); err == nil {
			rep.Findings = append(rep.Findings, Finding{
				Category: "hook_library",
				Severity: SeverityHigh,
				Path:     rel,
				Summary:  fmt.Sprintf("系统库目录仍存在钩子组件：%s", rel),
				Detail:   "请先确认 /etc/ld.so.preload 已不再引用该库，再进行人工备份移除。",
			})
		}
	}
}

func (s *Scanner) scanSystemdAndInit(rep *Report, canClean bool) {
	seenInfos := []os.FileInfo{}
	alreadySeen := func(fi os.FileInfo) bool {
		for _, prev := range seenInfos {
			if os.SameFile(prev, fi) {
				return true
			}
		}
		seenInfos = append(seenInfos, fi)
		return false
	}

	systemdActive := s.RunExternal && s.RootDir == "/" && dirExists("/run/systemd/system")
	for _, unit := range KnownSystemdUnits {
		if systemdActive {
			state := querySystemctlActive(unit)
			switch state {
			case "active", "activating", "reloading", "deactivating", "failed":
				rep.Findings = append(rep.Findings, Finding{
					Category: "systemd_unit",
					Severity: SeverityHigh,
					Path:     unit,
					Summary:  fmt.Sprintf("systemd 服务单元处于非静止状态：%s (%s)", unit, state),
					Detail:   "CEMS 服务默认含 RefuseManualStop=yes 与 Restart=on-failure，需移除失效单元并 daemon-reload。",
				})
			}
		}
		for _, dir := range []string{"/lib/systemd/system", "/usr/lib/systemd/system", "/etc/systemd/system"} {
			rel := filepath.Join(dir, unit)
			full := s.hostPath(rel)
			fi, err := os.Stat(full)
			if err != nil || alreadySeen(fi) {
				continue
			}
			content, _ := os.ReadFile(full)
			refsCems := bytes.Contains(content, []byte(TargetAppDir))
			rep.Findings = append(rep.Findings, Finding{
				Category:        "systemd_unit",
				Severity:        SeverityWarning,
				Path:            rel,
				Summary:         fmt.Sprintf("服务单元文件残留：%s", rel),
				OrphanCleanable: canClean && refsCems,
			})
		}
	}

	initRel := "/etc/init.d/cems"
	initFull := s.hostPath(initRel)
	if content, err := os.ReadFile(initFull); err == nil {
		rep.Findings = append(rep.Findings, Finding{
			Category:        "sysv_init",
			Severity:        SeverityWarning,
			Path:            initRel,
			Summary:         "SysV 启动脚本残留：/etc/init.d/cems",
			OrphanCleanable: canClean && bytes.Contains(content, []byte(TargetAppDir)),
		})
	}
}

func (s *Scanner) scanAutostart(rep *Report, canClean bool) {
	for _, rel := range KnownAutostartFiles {
		full := s.hostPath(rel)
		content, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		if bytes.Contains(content, []byte(TargetAppDir)) {
			rep.Findings = append(rep.Findings, Finding{
				Category:        "autostart",
				Severity:        SeverityWarning,
				Path:            rel,
				Summary:         fmt.Sprintf("桌面全局自启动项残留：%s", rel),
				OrphanCleanable: canClean,
			})
		}
	}
}

func (s *Scanner) scanFilesystemResiduals(rep *Report, canClean bool) {
	if s.nonEmptyDirExists(TargetAppDir) {
		rep.Findings = append(rep.Findings, Finding{
			Category: "filesystem",
			Severity: SeverityWarning,
			Path:     TargetAppDir,
			Summary:  fmt.Sprintf("安装目录仍存在非空文件：%s", TargetAppDir),
		})
	}

	cleanableExtras := []struct {
		rel     string
		summary string
	}{
		{"/etc/cems", "全局配置目录残留：/etc/cems"},
		{"/boot/proc.kallsyms.map", "内核驱动导出的符号表残留：/boot/proc.kallsyms.map"},
	}
	for _, item := range cleanableExtras {
		if _, err := os.Lstat(s.hostPath(item.rel)); err == nil {
			rep.Findings = append(rep.Findings, Finding{
				Category:        "filesystem",
				Severity:        SeverityWarning,
				Path:            item.rel,
				Summary:         item.summary,
				OrphanCleanable: canClean,
			})
		}
	}

	infoExtras := []string{
		"/etc/vrv/sys.conf",
		"/var/vrv",
		"/var/usbtoollog",
		"/var/log/vrv",
		"/var/log/rundebug/VRV",
		"/tmp/.cems_del",
	}
	for _, rel := range infoExtras {
		if _, err := os.Lstat(s.hostPath(rel)); err == nil {
			rep.Findings = append(rep.Findings, Finding{
				Category: "filesystem",
				Severity: SeverityInfo,
				Path:     rel,
				Summary:  fmt.Sprintf("发现历史运行数据或日志残留：%s", rel),
			})
		}
	}
}

func (s *Scanner) scanDpkgWrapper(rep *Report) {
	hasBack := fileExists(s.hostPath("/usr/bin/dpkg.back"))
	hasSh := fileExists(s.hostPath("/usr/bin/dpkg.sh"))
	dpkgPath := s.hostPath("/usr/bin/dpkg")

	nonELF := false
	if f, err := os.Open(dpkgPath); err == nil {
		hdr := make([]byte, 4)
		n, _ := f.Read(hdr)
		f.Close()
		if n == 4 && !bytes.Equal(hdr, []byte{0x7f, 'E', 'L', 'F'}) {
			nonELF = true
		}
	}

	if hasBack || hasSh || nonELF {
		rep.Findings = append(rep.Findings, Finding{
			Category: "dpkg_wrapper",
			Severity: SeverityHigh,
			Path:     "/usr/bin/dpkg",
			Summary:  "检测到 /usr/bin/dpkg 非原生 ELF 或存在 /usr/bin/dpkg.back 包装痕迹",
			Detail:   "软件安装管控模块曾包装系统 dpkg；请人工校验 /usr/bin/dpkg.back 的 ELF 完整性与签名后再评估恢复。",
		})
	}
}

func (s *Scanner) scanPolicyBackups(rep *Report) {
	for _, rel := range KnownPolicyBackups {
		if fileExists(s.hostPath(rel)) {
			rep.Findings = append(rep.Findings, Finding{
				Category: "policy_backup",
				Severity: SeverityInfo,
				Path:     rel,
				Summary:  fmt.Sprintf("发现历史策略生成的系统文件备份：%s", rel),
				Detail:   "请人工比对当前系统原配置（如截图工具、CUPS、Samba、GRUB/IPv6）是否正常，工具不会自动覆盖。",
			})
		}
	}
}

func (s *Scanner) scanFirewallChains(rep *Report) {
	if !s.RunExternal || s.RootDir != "/" || os.Geteuid() != 0 {
		return
	}
	for _, bin := range []string{"iptables", "ip6tables"} {
		path, err := exec.LookPath(bin)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := exec.CommandContext(ctx, path, "-S").Output()
		cancel()
		if err == nil && (bytes.Contains(out, []byte("CEMS_EXCEPT_IN")) || bytes.Contains(out, []byte("CEMS_EXCEPT_OUT"))) {
			rep.Findings = append(rep.Findings, Finding{
				Category: "firewall",
				Severity: SeverityWarning,
				Path:     bin,
				Summary:  fmt.Sprintf("运行态 %s 仍挂载 CEMS_EXCEPT_IN/OUT 自定义规则链", bin),
				Detail:   "若终端网络受限，请核查 netfilter 规则链或重启系统释放运行态规则。",
			})
		}
	}
}

func querySystemctlActive(unit string) string {
	path, err := exec.LookPath("systemctl")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, path, "is-active", unit).Output()
	return strings.TrimSpace(string(out))
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
