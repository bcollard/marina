package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKubeconfigServerHost(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.kubeconfig")
	if err := os.WriteFile(p, []byte("clusters:\n- cluster:\n    certificate-authority-data: x\n    server: https://172.30.255.50:7001\n  name: c\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := kubeconfigServerHost(p); got != "172.30.255.50" {
		t.Errorf("got %q", got)
	}
}
