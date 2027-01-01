// Package localnet diagnoses macOS Local Network Privacy (Apple TN3179) for the
// marina VM.
//
// macOS blocks programs started from most apps (iTerm2, Ghostty, VS Code…, but
// not Terminal.app) from connecting to addresses on directly attached networks
// unless the app holds the Local Network permission. The VM's lima0 IP is on such
// a network (bridge100), so a blocked kubectl fails within milliseconds with
// "connect: no route to host". Routed destinations (the kind network, including
// marina's routed address), loopback and the internet are never blocked.
//
// A macOS bug adds a second case: System Settings shows the app as allowed, and
// nehelper logs "Local network allowed by preference for <app>", yet the kernel
// keeps dropping the connections. Turning the app off and on again in System
// Settings makes macOS apply it. Verified on macOS 27.3 (2027-01-01).
package localnet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// App is the app macOS holds responsible for this process: the first ancestor
// that is a bundle's main executable.
type App struct {
	Name     string // e.g. "iTerm"
	BundleID string // e.g. "com.googlecode.iterm2"
	Path     string // e.g. "/Applications/iTerm.app"
}

// Exempt reports whether macOS never applies Local Network Privacy to programs
// this app starts: TN3179 exempts command-line tools run from Terminal.
func (a App) Exempt() bool { return a.BundleID == "com.apple.Terminal" }

// Label is how the app is named to the user.
func (a App) Label() string {
	switch {
	case a.Name != "" && a.BundleID != "":
		return fmt.Sprintf("%s (%s)", a.Name, a.BundleID)
	case a.Name != "":
		return a.Name
	default:
		return "your terminal app"
	}
}

// ResponsibleApp walks the parent processes up to the first one that runs from
// inside an .app bundle. ok is false when there is none (SSH session, launchd),
// in which case macOS does not apply Local Network Privacy either.
func ResponsibleApp() (App, bool) {
	pid := os.Getppid()
	for i := 0; i < 32 && pid > 1; i++ {
		out, err := exec.Command("ps", "-o", "ppid=,comm=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			return App{}, false
		}
		ppid, comm, ok := parsePSLine(string(out))
		if !ok {
			return App{}, false
		}
		if bundle := bundleOf(comm); bundle != "" {
			return appFromBundle(bundle), true
		}
		pid = ppid
	}
	return App{}, false
}

// parsePSLine splits `ps -o ppid=,comm=` output: the parent PID, then the
// executable path (which may contain spaces).
func parsePSLine(line string) (ppid int, comm string, ok bool) {
	line = strings.TrimSpace(line)
	i := strings.IndexAny(line, " \t")
	if i < 0 {
		return 0, "", false
	}
	n, err := strconv.Atoi(line[:i])
	if err != nil {
		return 0, "", false
	}
	return n, strings.TrimSpace(line[i:]), true
}

// bundleOf returns the .app path when exe is a bundle's main executable
// (".../X.app/Contents/MacOS/x"), else "".
func bundleOf(exe string) string {
	const marker = ".app/Contents/MacOS/"
	i := strings.Index(exe, marker)
	if i < 0 {
		return ""
	}
	// Helpers nested inside another bundle (…/Frameworks/Helper.app/…) still
	// count as their own app, which matches how macOS attributes them.
	return exe[:i+len(".app")]
}

func appFromBundle(bundle string) App {
	a := App{Path: bundle, Name: strings.TrimSuffix(filepath.Base(bundle), ".app")}
	info := filepath.Join(bundle, "Contents", "Info.plist")
	if v := plistString(info, "CFBundleIdentifier"); v != "" {
		a.BundleID = v
	}
	if v := plistString(info, "CFBundleName"); v != "" {
		a.Name = v
	}
	return a
}

func plistString(plist, key string) string {
	out, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", plist).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Result of probing the VM IP from this process.
type Result struct {
	Reachable bool
	// Blocked: the connect failed with EHOSTUNREACH almost at once, which is how
	// the macOS network policy layer (NECP) refuses a local network connection.
	Blocked bool
	Err     error
}

// blockedWithin is how fast a policy refusal comes back: measured at 2–9 ms,
// whereas a real unreachable host takes ARP's timeout (~1 s or more).
const blockedWithin = 500 * time.Millisecond

// Probe connects to ip:port (the VM's sshd on 22 is always listening).
func Probe(ctx context.Context, ip string, port int) Result {
	d := net.Dialer{Timeout: 3 * time.Second}
	start := time.Now()
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if err == nil {
		_ = c.Close()
		return Result{Reachable: true}
	}
	return Result{Blocked: errors.Is(err, syscall.EHOSTUNREACH) && time.Since(start) < blockedWithin, Err: err}
}

// AllowedByPreference reports whether, since `since`, macOS logged that it
// allows the app by preference: if connections are blocked at the same time,
// that is the macOS bug where the stored choice is not applied. Reading the
// unified log needs no privileges.
func AllowedByPreference(ctx context.Context, bundleID string, since time.Time) bool {
	if bundleID == "" {
		return false
	}
	out, err := exec.CommandContext(ctx, "/usr/bin/log", "show",
		"--start", since.Add(-time.Second).Format("2006-01-02 15:04:05"),
		"--style", "compact", "--info",
		"--predicate", `process == "nehelper" AND eventMessage CONTAINS "allowed by preference"`,
	).Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "("+bundleID+")")
}

// OpenSettings opens System Settings › Privacy & Security. No URL reaches the
// Local Network list itself on macOS 27.3, and Settings search does not find
// it; the caller tells the user where the row is.
func OpenSettings() error {
	return exec.Command("/usr/bin/open", "x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension").Run()
}

// SettingsPath is where the switch is, in words.
const SettingsPath = "System Settings › Privacy & Security › Local Network (the row after Focus)"
