package localnet

import (
	"context"
	"net"
	"testing"
)

func TestParsePSLine(t *testing.T) {
	ppid, comm, ok := parsePSLine("  2463 /Applications/Visual Studio Code.app/Contents/MacOS/Electron\n")
	if !ok || ppid != 2463 || comm != "/Applications/Visual Studio Code.app/Contents/MacOS/Electron" {
		t.Fatalf("got %d %q %v", ppid, comm, ok)
	}
	if _, _, ok := parsePSLine("garbage"); ok {
		t.Error("want !ok for a line without a PID")
	}
}

func TestBundleOf(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/iTerm.app/Contents/MacOS/iTerm2":                       "/Applications/iTerm.app",
		"/Applications/Ghostty.app/Contents/MacOS/ghostty":                    "/Applications/Ghostty.app",
		"/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal": "/System/Applications/Utilities/Terminal.app",
		"/bin/zsh": "",
		"-zsh":     "",
	} {
		if got := bundleOf(exe); got != want {
			t.Errorf("bundleOf(%q) = %q, want %q", exe, got, want)
		}
	}
}

func TestExempt(t *testing.T) {
	if !(App{BundleID: "com.apple.Terminal"}).Exempt() {
		t.Error("Terminal.app is exempt (TN3179)")
	}
	if (App{BundleID: "com.googlecode.iterm2"}).Exempt() {
		t.Error("iTerm2 is not exempt")
	}
}

func TestProbeReachable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			c.Close()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	if r := Probe(context.Background(), "127.0.0.1", port); !r.Reachable || r.Blocked {
		t.Fatalf("loopback probe: %+v", r)
	}
}
