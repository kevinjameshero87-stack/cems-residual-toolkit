package doctor

const (
	Version       = "1.0.0"
	TargetPackage = "cn.com.vrv.cems"
	TargetAppDir  = "/opt/apps/cn.com.vrv.cems"
)

const (
	SeverityHigh    = "HIGH"
	SeverityWarning = "WARN"
	SeverityInfo    = "INFO"
)

var KnownSystemdUnits = []string{
	"cems.service",
	"vwatch.service",
	"vupgrade.service",
	"vsec.service",
	"cemsker.service",
	"VRVydccUDISKCHECK.service",
	"com.vrv.ydccUDiskCheck.service",
	"procrun.service",
	"gha.service",
}

var KnownAutostartFiles = []string{
	"/etc/xdg/autostart/com.vrv.cems.desktop",
	"/etc/xdg/autostart/com.vrv.cemsuser.desktop",
	"/etc/xdg/autostart/com.vrv.ydcc_auto_run_user.desktop",
	"/etc/xdg/autostart/watermark.desktop",
}

var KnownDaemonNames = map[string]bool{
	"vwatch":     true,
	"vpengine":   true,
	"vupgrade":   true,
	"udiskCheck": true,
	"commonback": true,
	"cksrv":      true,
	"dlpsvr":     true,
	"gha":        true,
	"procrun":    true,
}

var KnownPreloadLibraries = []string{
	"libvhook.so",
	"libcliphook.so",
	"libinject.so",
	"libmailhook.so",
	"libuebahook.so",
	"libfileophook.so",
	"librnhook.so",
	"libotherHide.so",
	"libsafeHide.so",
}

var KnownSystemHookPaths = []string{
	"/usr/lib/libfileophook.so",
	"/usr/lib/libbackupFile.so",
	"/usr/lib/libinject.so",
	"/lib/aarch64-linux-gnu/libmailhook.so",
	"/lib/aarch64-linux-gnu/librnhook.so",
	"/lib/aarch64-linux-gnu/libotherHide.so",
	"/lib/aarch64-linux-gnu/libsafeHide.so",
	"/lib/x86_64-linux-gnu/libmailhook.so",
	"/lib/x86_64-linux-gnu/librnhook.so",
	"/lib/x86_64-linux-gnu/libotherHide.so",
	"/lib/x86_64-linux-gnu/libsafeHide.so",
}

var KnownPolicyBackups = []string{
	"/usr/bin/mate-screenshot.bak",
	"/usr/bin/zenity.bak",
	"/etc/cups/cupsd.conf.bak",
	"/usr/share/samba/smb.conf_cems_back",
	"/etc/default/.grub_bak/grub",
	"/etc/.sysctl_bak/sysctl.conf",
	"/etc/baseline_recover/recover.conf",
}

type PackageStatus struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	ErrorFlag string `json:"error_flag"`
	Version   string `json:"version,omitempty"`
}

type Finding struct {
	Category        string `json:"category"`
	Severity        string `json:"severity"`
	Path            string `json:"path,omitempty"`
	Summary         string `json:"summary"`
	Detail          string `json:"detail,omitempty"`
	OrphanCleanable bool   `json:"orphan_cleanable"`
}

type Report struct {
	ToolVersion   string        `json:"tool_version"`
	Timestamp     string        `json:"timestamp"`
	Hostname      string        `json:"hostname"`
	OSPrettyName  string        `json:"os_pretty_name"`
	Kernel        string        `json:"kernel"`
	Arch          string        `json:"arch"`
	RunningAsRoot bool          `json:"running_as_root"`
	Package       PackageStatus `json:"package"`
	Findings      []Finding     `json:"findings"`
	Clean         bool          `json:"clean"`
}

type CleanupAction struct {
	Action     string `json:"action"`
	Target     string `json:"target"`
	BackupPath string `json:"backup_path,omitempty"`
}

type CleanupResult struct {
	Timestamp  string          `json:"timestamp"`
	BackupDir  string          `json:"backup_dir"`
	Actions    []CleanupAction `json:"actions"`
	PostReport Report          `json:"post_report"`
}
