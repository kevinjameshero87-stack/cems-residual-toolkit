package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseDpkgStatusFile(t *testing.T) {
	tmp := t.TempDir()
	statusPath := filepath.Join(tmp, "status")
	sample := strings.Join([]string{
		"Package: bash",
		"Status: install ok installed",
		"Version: 5.0-6",
		"",
		"Package: cn.com.vrv.cems",
		"Status: install reinstreq half-installed",
		"Version: 8.1.2509.1710",
		"",
	}, "\n")
	if err := os.WriteFile(statusPath, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}

	st := ParseDpkgStatusFile(statusPath, TargetPackage)
	if st.Status != "half-installed" || st.ErrorFlag != "reinstreq" || st.Version != "8.1.2509.1710" {
		t.Fatalf("unexpected status: %+v", st)
	}

	stMissing := ParseDpkgStatusFile(statusPath, "nonexistent.pkg")
	if stMissing.Status != "not-installed" {
		t.Fatalf("expected not-installed, got %+v", stMissing)
	}
}

func TestCleanOrphansRefusesWhenInstalled(t *testing.T) {
	root := t.TempDir()
	dpkgDir := filepath.Join(root, "var/lib/dpkg")
	if err := os.MkdirAll(dpkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	status := "Package: cn.com.vrv.cems\nStatus: install ok installed\nVersion: 8.1.2509.1710\n\n"
	if err := os.WriteFile(filepath.Join(dpkgDir, "status"), []byte(status), 0o644); err != nil {
		t.Fatal(err)
	}

	cleaner := NewCleaner(root, false)
	if _, err := cleaner.CleanOrphans(); err == nil {
		t.Fatal("expected CleanOrphans to refuse when package is still installed")
	}
}

func TestScanAndCleanOrphansEndToEnd(t *testing.T) {
	root := t.TempDir()

	for _, d := range []string{
		"var/lib/dpkg",
		"etc/xdg/autostart",
		"etc/cems",
		"lib/systemd/system",
		"etc/init.d",
		"lib/aarch64-linux-gnu",
		"boot",
	} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// 软件包已卸载状态
	if err := os.WriteFile(filepath.Join(root, "var/lib/dpkg/status"), []byte("Package: bash\nStatus: install ok installed\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. /etc/ld.so.preload 同时包含其他厂商条目 + 已悬空的 CEMS libvhook.so 条目
	preloadContent := "/usr/local/lib/other_security.so\n/opt/apps/cn.com.vrv.cems/files/cems/protect/libvhook.so\n"
	if err := os.WriteFile(filepath.Join(root, "etc/ld.so.preload"), []byte(preloadContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. /etc/ld.so.conf 含失效 CEMS 路径
	ldConfContent := "include /etc/ld.so.conf.d/*.conf\n/opt/apps/cn.com.vrv.cems/files/cems/protect\n"
	if err := os.WriteFile(filepath.Join(root, "etc/ld.so.conf"), []byte(ldConfContent), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. 遗留 systemd 单元、init.d、自启动桌面项、/etc/cems 与 /boot/proc.kallsyms.map
	unitContent := "[Service]\nExecStart=/opt/apps/cn.com.vrv.cems/files/cems/vupgrade -service\n"
	if err := os.WriteFile(filepath.Join(root, "lib/systemd/system/vupgrade.service"), []byte(unitContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc/init.d/cems"), []byte("#!/bin/sh\n/opt/apps/cn.com.vrv.cems/files/cems/vpengine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	autoContent := "[Desktop Entry]\nExec=/opt/apps/cn.com.vrv.cems/files/cems/userstart\n"
	if err := os.WriteFile(filepath.Join(root, "etc/xdg/autostart/com.vrv.cemsuser.desktop"), []byte(autoContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "etc/cems/vpengine.conf"), []byte("name=vpengine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "boot/proc.kallsyms.map"), []byte("0000 T _text\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 先执行体检：应检出所有上述残留
	rep := NewScanner(root, false).Scan()
	if rep.Clean || len(rep.Findings) < 6 {
		t.Fatalf("expected >= 6 findings before cleanup, got clean=%v findings=%d", rep.Clean, len(rep.Findings))
	}

	// 执行收尾清理
	res, err := NewCleaner(root, false).CleanOrphans()
	if err != nil {
		t.Fatalf("CleanOrphans error: %v", err)
	}
	if len(res.Actions) != 7 {
		t.Fatalf("expected 7 cleanup actions, got %d: %+v", len(res.Actions), res.Actions)
	}
	if !res.PostReport.Clean {
		t.Fatalf("expected post-cleanup report to be clean, remaining findings: %+v", res.PostReport.Findings)
	}

	// 验证其他厂商在 /etc/ld.so.preload 中的条目完好保留
	afterPreload, err := os.ReadFile(filepath.Join(root, "etc/ld.so.preload"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(afterPreload)) != "/usr/local/lib/other_security.so" {
		t.Fatalf("unexpected ld.so.preload after cleanup: %q", string(afterPreload))
	}
}
