package cli

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bcollard/marina/internal/config"
	"github.com/bcollard/marina/internal/guest"
	"github.com/bcollard/marina/internal/kind"
	"github.com/bcollard/marina/internal/localnet"
	"github.com/bcollard/marina/internal/routing"
)

// checkRoutedAddress verifies the VM's loopback carries the routed address.
func checkRoutedAddress(ctx context.Context, g *guest.Client, cfg *config.Config) doctorCheck {
	ip := cfg.RoutedAddress()
	ok, err := routing.CheckRoutedAddress(ctx, g, ip)
	switch {
	case err != nil:
		return doctorCheck{ID: checkIDRoutedAddr, Status: checkWarn, Message: fmt.Sprintf("Cannot check the routed address: %v", err)}
	case ok:
		return doctorCheck{ID: checkIDRoutedAddr, Status: checkOK, Message: fmt.Sprintf("The VM owns the routed address %s (kubeconfigs and published ports)", ip)}
	default:
		return doctorCheck{
			ID: checkIDRoutedAddr, Status: checkFail,
			Message: fmt.Sprintf("The VM does not own the routed address %s: clusters' API servers are unreachable from the Mac", ip),
			Fix:     fmt.Sprintf("marina up -c %s   (or run /usr/local/sbin/no-nat-kind.sh inside the VM)", configFile),
			Fixable: true,
		}
	}
}

// checkLocalNetwork probes the VM's lima0 IP from this process. A refusal in
// milliseconds is macOS Local Network Privacy blocking programs started from
// the responsible app. It warns only when something marina set up still needs
// the VM IP (a cluster kubeconfig created before v0.3.18): clusters, published
// ports and LoadBalancer IPs otherwise use routed addresses, which macOS does
// not police. Marina UI runs doctor as its child, and Marina UI itself is
// rarely allowed Local Network access, nor does it need it.
func checkLocalNetwork(ctx context.Context, g *guest.Client, cfg *config.Config) doctorCheck {
	vmIP, err := routing.Lima0IP(ctx, g)
	if err != nil {
		return doctorCheck{ID: checkIDLocalNet, Status: checkWarn, Message: fmt.Sprintf("Cannot resolve the VM IP: %v", err)}
	}
	since := time.Now()
	r := localnet.Probe(ctx, vmIP, 22)
	if r.Reachable {
		return doctorCheck{ID: checkIDLocalNet, Status: checkOK, Message: fmt.Sprintf("macOS lets programs started here reach the VM IP %s", vmIP)}
	}
	if !r.Blocked {
		return doctorCheck{ID: checkIDLocalNet, Status: checkWarn, Message: fmt.Sprintf("Cannot reach the VM IP %s: %v", vmIP, r.Err)}
	}
	app, _ := localnet.ResponsibleApp()
	if len(vmIPKubeconfigs(cfg)) == 0 {
		return doctorCheck{
			ID: checkIDLocalNet, Status: checkOK,
			Message: fmt.Sprintf("Programs started from %s cannot reach the VM IP %s (macOS Local Network Privacy), and nothing marina set up needs it: clusters and published ports use %s",
				app.Label(), vmIP, cfg.RoutedAddress()),
		}
	}
	detail := "Clusters created by marina v0.3.18+ use the routed address and are not affected; tools pointed at the VM IP are."
	if localnet.AllowedByPreference(ctx, app.BundleID, since) {
		detail = "macOS lists the app as allowed but does not apply it (a macOS bug): turn it off and on again. " + detail
	}
	return doctorCheck{
		ID: checkIDLocalNet, Status: checkWarn,
		Message: fmt.Sprintf("macOS Local Network Privacy blocks programs started from %s from reaching the VM IP %s", app.Label(), vmIP),
		Detail:  detail,
		Fix:     "marina local-network",
	}
}

// checkKubeconfigAddresses flags marina kubeconfigs whose server is neither the
// routed address nor loopback: clusters created before v0.3.18, pointed at the
// lima0 IP. Nil when there are no kubeconfigs.
func checkKubeconfigAddresses(cfg *config.Config) *doctorCheck {
	dir := filepath.Dir(kind.KindKubeconfigPath("x"))
	files, _ := filepath.Glob(filepath.Join(dir, "*.kubeconfig"))
	if len(files) == 0 {
		return nil
	}
	routed := cfg.RoutedAddress()
	old := vmIPKubeconfigs(cfg)
	if len(old) == 0 {
		return &doctorCheck{ID: checkIDKubeAddr, Status: checkOK,
			Message: fmt.Sprintf("Cluster kubeconfigs use the routed address %s or loopback", routed)}
	}
	sort.Strings(old)
	return &doctorCheck{
		ID: checkIDKubeAddr, Status: checkWarn,
		Message: fmt.Sprintf("Cluster(s) %s point at the VM IP (created before marina v0.3.18)", strings.Join(old, ", ")),
		Detail:  "macOS Local Network Privacy can block that address for programs started from iTerm2, Ghostty, VS Code…, and the VM IP can change when the VM restarts.",
		Fix:     "recreate them: marina cluster delete <name> && marina cluster create <name>",
	}
}

// vmIPKubeconfigs names the marina clusters whose kubeconfig server is neither
// the routed address nor loopback: the VM IP, as before v0.3.18.
func vmIPKubeconfigs(cfg *config.Config) []string {
	dir := filepath.Dir(kind.KindKubeconfigPath("x"))
	files, _ := filepath.Glob(filepath.Join(dir, "*.kubeconfig"))
	routed := cfg.RoutedAddress()
	var old []string
	for _, f := range files {
		host := kubeconfigServerHost(f)
		if host == "" || host == routed || host == "127.0.0.1" {
			continue
		}
		old = append(old, strings.TrimSuffix(filepath.Base(f), ".kubeconfig"))
	}
	return old
}

// kubeconfigServerHost returns the host of the first `server:` URL in a
// kubeconfig, without parsing the whole file.
func kubeconfigServerHost(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "server:") {
			continue
		}
		u, err := url.Parse(strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "server:")), `"'`))
		if err != nil {
			return ""
		}
		return u.Hostname()
	}
	return ""
}
