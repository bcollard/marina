package vm

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// hostagentLogs are the files Lima's hostagent writes in the instance dir.
// Lima truncates both every time it starts the instance, so a crash trace is
// gone as soon as the VM is started again.
var hostagentLogs = []string{"ha.stdout.log", "ha.stderr.log"}

// PreviousLogSuffix is appended to a hostagent log kept from the previous run.
const PreviousLogSuffix = ".1"

// RotateHostagentLogs renames each non-empty hostagent log to <name>.1,
// replacing the copy kept from the run before. Call it before starting the
// instance. A missing or empty log is left alone so a failed start does not
// replace a useful previous copy with nothing.
func RotateHostagentLogs(instDir string) error {
	var errs []error
	for _, name := range hostagentLogs {
		p := filepath.Join(instDir, name)
		fi, err := os.Stat(p)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && fi.Size() == 0) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.Rename(p, p+PreviousLogSuffix); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// HostagentCrash reports how the hostagent log at path ended, when it ended in
// a Go runtime crash: the first "fatal error:" or "panic:" line (Go prints them
// at the start of a line, outside the JSON log records) plus the signal, if
// one is named. It returns "" for a log that ended normally or cannot be read.
func HostagentCrash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	var first, signal string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "{") {
			continue
		}
		if first == "" && (strings.HasPrefix(line, "fatal error:") || strings.HasPrefix(line, "panic:")) {
			first = line
		}
		if signal == "" && strings.HasPrefix(line, "SIG") {
			signal = line // e.g. "SIGSEGV: segmentation violation"
		}
		if signal == "" && strings.Contains(line, "runtime.sighandler(") {
			signal = sighandlerSignal(line)
		}
	}
	if first == "" {
		return ""
	}
	if signal != "" {
		return fmt.Sprintf("%s (%s)", first, signal)
	}
	return first
}

// sighandlerSignal names the signal in a "runtime.sighandler(0x5, ...)" frame,
// which is all a "panic during panic" trace keeps of it.
func sighandlerSignal(line string) string {
	_, rest, ok := strings.Cut(line, "runtime.sighandler(")
	if !ok {
		return ""
	}
	num, _, _ := strings.Cut(rest, ",")
	names := map[string]string{
		"0x4": "SIGILL", "0x5": "SIGTRAP", "0x6": "SIGABRT",
		"0x7": "SIGEMT", "0x8": "SIGFPE", "0xa": "SIGBUS", "0xb": "SIGSEGV",
	}
	if n, ok := names[num]; ok {
		return n
	}
	return "signal " + num
}
