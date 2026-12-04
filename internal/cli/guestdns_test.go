package cli

import (
	"os/exec"
	"strings"
	"testing"
)

func TestGuestDNSScriptParses(t *testing.T) {
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(guestDNSScript)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v\n%s", err, out)
	}
	if !strings.Contains(guestDNSScript, "\n"+guestDNSDropIn+"MARINA_EOF\n") {
		t.Error("drop-in is not embedded verbatim in the heredoc")
	}
}
