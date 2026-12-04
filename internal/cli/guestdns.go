package cli

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/bcollard/marina/internal/guest"
)

// guestDNSDropIn keeps eth0 (Lima's user-mode network) out of the guest's DNS.
//
// On vz, Lima's user-mode network is gvisor-tap-vsock running inside the
// hostagent process, and its DNS server (the eth0 gateway, 192.168.5.2)
// resolves every query with the macOS libc resolver. systemd-resolved sends
// each query to every link that has a DNS server, so all guest lookups,
// including the kind nodes' (Docker's embedded DNS forwards to the resolved
// stub), went through it. A SIGTRAP inside res_ninit on that path crashed
// the hostagent and took the VM down with it (2026-12-02, 2026-12-03).
//
// lima0 already gets a DNS server from macOS's vzNAT DHCP: the bridge
// gateway, where mDNSResponder answers. It honours /etc/resolver and VPN
// split DNS (verified), which Go's pure resolver would not, so the guest
// keeps one DNS path and it never runs inside the hostagent.
//
// Netplan writes eth0's config as 10-netplan-eth0.network in /run; a drop-in
// in /etc applies to it and survives reboots. An empty DNS= clears netplan's
// static 192.168.5.2.
const guestDNSDropInDir = "/etc/systemd/network/10-netplan-eth0.network.d"

const guestDNSDropIn = `# Managed by marina: keep the guest's DNS off the hostagent (see marina's CLAUDE.md).
[Network]
DNS=
Domains=
DNSDefaultRoute=false

[DHCPv4]
UseDNS=false
UseDomains=false
`

// guestDNSScript installs the drop-in and applies it without a reboot. It also
// pins host.docker.internal in /etc/hosts: Lima serves that name (marina's
// hostResolver.hosts) only from the eth0 DNS server. Lima's boot script
// rewrites only the host.lima.internal line, so ours persists.
// It prints "changed" when it touched anything.
var guestDNSScript = fmt.Sprintf(`set -euo pipefail
dir=%s
want=$(cat <<'MARINA_EOF'
%sMARINA_EOF
)
changed=0
if [ "$(cat "$dir/marina-dns.conf" 2>/dev/null)" != "$want" ]; then
  mkdir -p "$dir"
  printf '%%s\n' "$want" > "$dir/marina-dns.conf"
  networkctl reload
  networkctl reconfigure eth0
  changed=1
fi
gw=$(awk '$2 == "host.lima.internal" {print $1; exit}' /etc/hosts)
if [ -n "$gw" ] && ! grep -qE '[[:space:]]host\.docker\.internal([[:space:]]|$)' /etc/hosts; then
  printf '%%s\thost.docker.internal\t# marina\n' "$gw" >> /etc/hosts
  changed=1
fi
[ "$changed" = 1 ] && echo changed || true
`, guestDNSDropInDir, guestDNSDropIn)

// reconcileGuestDNS makes lima0's DNS server the guest's only one. Idempotent:
// a no-op once the drop-in is in place.
func reconcileGuestDNS(ctx context.Context, g *guest.Client) error {
	out, err := g.Run(ctx, shellQuote([]string{"sudo", "bash", "-c", guestDNSScript}))
	if err != nil {
		return err
	}
	if strings.Contains(out, "changed") {
		slog.Info("Guest DNS now uses the vzNAT gateway only (eth0's resolver runs inside the hostagent)")
	}
	return nil
}

// eth0DNSRuntime turns eth0's DNS server back on until the next restart. Used
// by `doctor --fix` with the eth0 fallback route, for when lima0 stops working.
func eth0DNSRuntime(gw string) string {
	return fmt.Sprintf("sudo resolvectl dns eth0 %s && sudo resolvectl default-route eth0 true", gw)
}
