package doctor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Cleaner struct {
	RootDir     string
	RunExternal bool
}

func NewCleaner(rootDir string, runExternal bool) *Cleaner {
	if rootDir == "" {
		rootDir = "/"
	}
	return &Cleaner{
		RootDir:     rootDir,
		RunExternal: runExternal,
	}
}

func (c *Cleaner) hostPath(rel string) string {
	return filepath.Join(c.RootDir, strings.TrimPrefix(rel, "/"))
}

// CleanOrphans 仅在软件包已处于 not-installed 且安装主目录已移除的前提下，
// 自动备份并清理目标文件已不存在的悬空预加载项、失效 systemd 单元、失效自启动项与遗留配置目录。
func (c *Cleaner) CleanOrphans() (*CleanupResult, error) {
	pkg := ParseDpkgStatusFile(c.hostPath("/var/lib/dpkg/status"), TargetPackage)
	if pkg.Status != "not-installed" {
		return nil, fmt.Errorf("当前软件包 %s 状态为 %s（尚未完成卸载）；请先通过官方途径完成卸载后再执行残留收尾", TargetPackage, pkg.Status)
	}

	if entries, err := os.ReadDir(c.hostPath(TargetAppDir)); err == nil && len(entries) > 0 {
		return nil, errors.New("检测到 /opt/apps/cn.com.vrv.cems 目录仍非空，为避免破坏未卸载完的组件，已中止自动清理")
	}

	backupsBase := c.hostPath("/var/backups")
	if err := os.MkdirAll(backupsBase, 0o755); err != nil {
		return nil, fmt.Errorf("创建备份父目录失败: %w", err)
	}
	backupDir := filepath.Join(backupsBase, fmt.Sprintf("cems-orphan-clean-%s", time.Now().Format("20060102-150405")))
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return nil, fmt.Errorf("创建备份目录失败: %w", err)
	}

	res := &CleanupResult{
		Timestamp: time.Now().Format(time.RFC3339),
		BackupDir: backupDir,
		Actions:   []CleanupAction{},
	}

	ldChanged := false
	if changed, act, err := c.cleanDanglingPreload(backupDir); err != nil {
		return nil, err
	} else if changed {
		ldChanged = true
		res.Actions = append(res.Actions, act)
	}

	if changed, act, err := c.cleanDanglingLdConf(backupDir); err != nil {
		return nil, err
	} else if changed {
		ldChanged = true
		res.Actions = append(res.Actions, act)
	}

	if ldChanged && c.RunExternal && c.RootDir == "/" {
		runCmdQuiet("ldconfig")
	}

	systemdActs, err := c.cleanOrphanSystemdAndInit(backupDir)
	if err != nil {
		return nil, err
	}
	res.Actions = append(res.Actions, systemdActs...)
	if len(systemdActs) > 0 && c.RunExternal && c.RootDir == "/" && dirExists("/run/systemd/system") {
		runCmdQuiet("systemctl", "daemon-reload")
		runCmdQuiet("systemctl", "reset-failed")
	}

	autoActs, err := c.cleanOrphanAutostarts(backupDir)
	if err != nil {
		return nil, err
	}
	res.Actions = append(res.Actions, autoActs...)

	fsActs, err := c.cleanOrphanConfigs(backupDir)
	if err != nil {
		return nil, err
	}
	res.Actions = append(res.Actions, fsActs...)

	// 若主目录已是空目录，一并安全移除空壳目录
	if entries, err := os.ReadDir(c.hostPath(TargetAppDir)); err == nil && len(entries) == 0 {
		if os.Remove(c.hostPath(TargetAppDir)) == nil {
			res.Actions = append(res.Actions, CleanupAction{
				Action: "remove_empty_dir",
				Target: TargetAppDir,
			})
		}
	}

	res.PostReport = NewScanner(c.RootDir, c.RunExternal).Scan()
	return res, nil
}

func (c *Cleaner) cleanDanglingPreload(backupDir string) (bool, CleanupAction, error) {
	p := c.hostPath("/etc/ld.so.preload")
	fi, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return false, CleanupAction{}, nil
		}
		return false, CleanupAction{}, err
	}

	data, err := os.ReadFile(p)
	if err != nil {
		return false, CleanupAction{}, err
	}

	lines := strings.Split(string(data), "\n")
	kept := make([]string, 0, len(lines))
	removedAny := false

	for _, raw := range lines {
		code := raw
		if i := strings.Index(code, "#"); i >= 0 {
			code = code[:i]
		}
		tokens := strings.Fields(code)
		if len(tokens) == 1 && strings.HasPrefix(tokens[0], TargetAppDir+"/") {
			if _, statErr := os.Stat(c.hostPath(tokens[0])); os.IsNotExist(statErr) {
				removedAny = true
				continue
			}
		}
		kept = append(kept, raw)
	}

	if !removedAny {
		return false, CleanupAction{}, nil
	}

	bak := filepath.Join(backupDir, "ld.so.preload.bak")
	if err := copyFile(p, bak, fi.Mode()); err != nil {
		return false, CleanupAction{}, err
	}

	newContent := strings.Join(kept, "\n")
	if err := atomicWriteFile(p, []byte(newContent), fi.Mode()); err != nil {
		return false, CleanupAction{}, err
	}
	return true, CleanupAction{
		Action:     "clean_dangling_ld_preload",
		Target:     "/etc/ld.so.preload",
		BackupPath: bak,
	}, nil
}

func (c *Cleaner) cleanDanglingLdConf(backupDir string) (bool, CleanupAction, error) {
	p := c.hostPath("/etc/ld.so.conf")
	fi, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return false, CleanupAction{}, nil
		}
		return false, CleanupAction{}, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return false, CleanupAction{}, err
	}
	lines := strings.Split(string(data), "\n")
	kept := make([]string, 0, len(lines))
	removedAny := false
	for _, raw := range lines {
		code := raw
		if i := strings.Index(code, "#"); i >= 0 {
			code = code[:i]
		}
		if strings.Contains(code, TargetAppDir) {
			removedAny = true
			continue
		}
		kept = append(kept, raw)
	}
	if !removedAny {
		return false, CleanupAction{}, nil
	}
	bak := filepath.Join(backupDir, "ld.so.conf.bak")
	if err := copyFile(p, bak, fi.Mode()); err != nil {
		return false, CleanupAction{}, err
	}
	if err := atomicWriteFile(p, []byte(strings.Join(kept, "\n")), fi.Mode()); err != nil {
		return false, CleanupAction{}, err
	}
	return true, CleanupAction{
		Action:     "clean_dangling_ld_conf",
		Target:     "/etc/ld.so.conf",
		BackupPath: bak,
	}, nil
}

func (c *Cleaner) cleanOrphanSystemdAndInit(backupDir string) ([]CleanupAction, error) {
	var actions []CleanupAction
	systemdBak := filepath.Join(backupDir, "systemd")
	if err := os.MkdirAll(systemdBak, 0o700); err != nil {
		return nil, err
	}

	for _, unit := range KnownSystemdUnits {
		for _, dir := range []string{"/lib/systemd/system", "/usr/lib/systemd/system", "/etc/systemd/system"} {
			rel := filepath.Join(dir, unit)
			full := c.hostPath(rel)
			fi, err := os.Lstat(full)
			if err != nil || fi.IsDir() {
				continue
			}
			content, err := os.ReadFile(full)
			if err != nil || !bytes.Contains(content, []byte(TargetAppDir)) {
				continue
			}
			bak := filepath.Join(systemdBak, strings.ReplaceAll(strings.TrimPrefix(rel, "/"), "/", "_"))
			if err := copyFile(full, bak, 0o600); err != nil {
				return nil, err
			}
			if c.RunExternal && c.RootDir == "/" {
				runCmdQuiet("systemctl", "disable", unit)
			}
			// 同步移除 multi-user.target.wants 下的悬空软链
			wantsLink := c.hostPath(filepath.Join("/etc/systemd/system/multi-user.target.wants", unit))
			_ = os.Remove(wantsLink)

			if err := os.Remove(full); err == nil {
				actions = append(actions, CleanupAction{
					Action:     "remove_orphan_systemd_unit",
					Target:     rel,
					BackupPath: bak,
				})
			}
		}
	}

	initRel := "/etc/init.d/cems"
	initFull := c.hostPath(initRel)
	if content, err := os.ReadFile(initFull); err == nil && bytes.Contains(content, []byte(TargetAppDir)) {
		bak := filepath.Join(backupDir, "etc_init.d_cems.bak")
		if err := copyFile(initFull, bak, 0o700); err != nil {
			return nil, err
		}
		if err := os.Remove(initFull); err == nil {
			actions = append(actions, CleanupAction{
				Action:     "remove_orphan_init_script",
				Target:     initRel,
				BackupPath: bak,
			})
		}
	}
	return actions, nil
}

func (c *Cleaner) cleanOrphanAutostarts(backupDir string) ([]CleanupAction, error) {
	var actions []CleanupAction
	autoBak := filepath.Join(backupDir, "autostart")
	if err := os.MkdirAll(autoBak, 0o700); err != nil {
		return nil, err
	}
	for _, rel := range KnownAutostartFiles {
		full := c.hostPath(rel)
		content, err := os.ReadFile(full)
		if err != nil || !bytes.Contains(content, []byte(TargetAppDir)) {
			continue
		}
		bak := filepath.Join(autoBak, filepath.Base(rel))
		if err := copyFile(full, bak, 0o600); err != nil {
			return nil, err
		}
		if err := os.Remove(full); err == nil {
			actions = append(actions, CleanupAction{
				Action:     "remove_orphan_autostart",
				Target:     rel,
				BackupPath: bak,
			})
		}
	}
	return actions, nil
}

func (c *Cleaner) cleanOrphanConfigs(backupDir string) ([]CleanupAction, error) {
	var actions []CleanupAction

	etcCems := c.hostPath("/etc/cems")
	if fi, err := os.Stat(etcCems); err == nil && fi.IsDir() {
		bakDir := filepath.Join(backupDir, "etc_cems")
		if err := copyDir(etcCems, bakDir); err != nil {
			return nil, err
		}
		if err := os.RemoveAll(etcCems); err == nil {
			actions = append(actions, CleanupAction{
				Action:     "remove_orphan_config_dir",
				Target:     "/etc/cems",
				BackupPath: bakDir,
			})
		}
	}

	kallsyms := c.hostPath("/boot/proc.kallsyms.map")
	if fi, err := os.Stat(kallsyms); err == nil && !fi.IsDir() {
		bak := filepath.Join(backupDir, "boot_proc.kallsyms.map.bak")
		if err := copyFile(kallsyms, bak, 0o600); err != nil {
			return nil, err
		}
		if err := os.Remove(kallsyms); err == nil {
			actions = append(actions, CleanupAction{
				Action:     "remove_orphan_kallsyms_map",
				Target:     "/boot/proc.kallsyms.map",
				BackupPath: bak,
			})
		}
	}
	return actions, nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func copyDir(srcDir, dstDir string) error {
	return filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if info.Mode().IsRegular() {
			return copyFile(path, target, 0o600)
		}
		return nil
	})
}

func atomicWriteFile(target string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".cems-clean-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, target)
}

func runCmdQuiet(name string, args ...string) {
	path, err := exec.LookPath(name)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, path, args...).Run()
}
