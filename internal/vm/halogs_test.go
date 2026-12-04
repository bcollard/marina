package vm

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotateHostagentLogs(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ha.stderr.log", "crash trace")
	write("ha.stderr.log.1", "older run")
	write("ha.stdout.log", "") // empty: must not replace a previous copy
	write("ha.stdout.log.1", "kept")

	if err := RotateHostagentLogs(dir); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{"ha.stderr.log.1": "crash trace", "ha.stdout.log.1": "kept", "ha.stdout.log": ""}
	for name, content := range want {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if string(got) != content {
			t.Errorf("%s = %q, want %q", name, got, content)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ha.stderr.log")); !os.IsNotExist(err) {
		t.Errorf("ha.stderr.log should have been moved, stat err = %v", err)
	}

	// Nothing to rotate in an empty dir.
	if err := RotateHostagentLogs(t.TempDir()); err != nil {
		t.Errorf("empty dir: %v", err)
	}
}

func TestHostagentCrash(t *testing.T) {
	cases := []struct {
		name, log, want string
	}{
		{
			name: "clean run",
			log:  `{"level":"info","msg":"Shutting down the host agent"}` + "\n",
			want: "",
		},
		{
			name: "JSON message mentioning panic is not a crash",
			log:  `{"level":"debug","msg":"panic: nothing"}` + "\n",
			want: "",
		},
		{
			// Shape of the 2026-12-03 crash: the signal survives only in the
			// runtime.sighandler frame.
			name: "panic during panic",
			log: `{"level":"debug","msg":"Time sync"}
fatal error: semasleep on Darwin signal stack
panic during panic

goroutine 0 gp=0x1 m=22 mp=0x2 [idle]:
runtime.sighandler(0x5, 0x68c1cf401808?, 0x68c1cf3d1a40?, 0x68c1cef914a0)
`,
			want: "fatal error: semasleep on Darwin signal stack (SIGTRAP)",
		},
		{
			name: "ordinary nil dereference",
			log: `panic: runtime error: invalid memory address or nil pointer dereference
[signal SIGSEGV: segmentation violation code=0x2 addr=0x0 pc=0x1]
`,
			want: "panic: runtime error: invalid memory address or nil pointer dereference",
		},
		{
			name: "fatal signal header",
			log: `SIGBUS: bus error
PC=0x1 m=3 sigcode=1
fatal error: unexpected signal during runtime execution
`,
			want: "fatal error: unexpected signal during runtime execution (SIGBUS: bus error)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "ha.stderr.log")
			if err := os.WriteFile(p, []byte(tc.log), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := HostagentCrash(p); got != tc.want {
				t.Errorf("HostagentCrash = %q, want %q", got, tc.want)
			}
		})
	}
	if got := HostagentCrash(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Errorf("missing file: %q", got)
	}
}
