package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/bcollard/marina/internal/localnet"
	"github.com/bcollard/marina/internal/routing"
)

// newLocalNetworkCmd diagnoses macOS Local Network Privacy for the VM and walks
// the user through allowing their terminal app. macOS has no API to grant the
// permission (nor can an MDM grant it per app), so this guides rather than fixes.
func newLocalNetworkCmd() *cobra.Command {
	var noOpen bool
	var wait time.Duration
	cmd := &cobra.Command{
		Use:   "local-network",
		Short: "Check whether macOS Local Network Privacy blocks programs from your terminal app reaching the VM, and how to allow it",
		Long: `macOS blocks programs started from most apps (iTerm2, Ghostty, VS Code…, not
Terminal.app) from connecting to the VM's own IP unless the app is allowed in
System Settings › Privacy & Security › Local Network. A blocked kubectl fails
at once with "connect: no route to host".

Clusters created by marina v0.3.18 or later use the VM's routed address, which
macOS does not police, so they are not affected. This matters for older
clusters and for anything you point at the VM IP yourself.

This command names the app macOS holds responsible, tests the connection,
detects the macOS bug where the app is shown as allowed but still blocked,
opens System Settings, and waits until the connection works.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			_, g, err := connectToRunningVM(ctx)
			if err != nil {
				return err
			}
			vmIP, err := routing.Lima0IP(ctx, g)
			if err != nil {
				return fmt.Errorf("resolving the VM IP: %w", err)
			}

			app, found := localnet.ResponsibleApp()
			switch {
			case !found:
				fmt.Println("No app is responsible for this shell (SSH or launchd): macOS does not apply Local Network Privacy here.")
			case app.Exempt():
				fmt.Printf("Started from %s: macOS exempts programs run from Terminal.\n", app.Label())
			default:
				fmt.Printf("Started from %s.\n", app.Label())
			}

			since := time.Now()
			r := localnet.Probe(ctx, vmIP, 22)
			if r.Reachable {
				fmt.Printf("✓ Programs started here can reach the VM (%s).\n", vmIP)
				return nil
			}
			if !r.Blocked {
				return fmt.Errorf("cannot reach the VM at %s, but not because of Local Network Privacy: %v — try 'marina doctor'", vmIP, r.Err)
			}

			buggy := localnet.AllowedByPreference(ctx, app.BundleID, since)
			fmt.Printf("✗ macOS blocks programs started from %s from reaching the VM (%s).\n\n", app.Label(), vmIP)
			fmt.Println(localNetworkAdvice(app, buggy))

			if noOpen || !isInteractive() {
				return nil
			}
			if err := localnet.OpenSettings(); err == nil {
				fmt.Println("\nOpened System Settings › Privacy & Security.")
			}
			if wait <= 0 {
				return nil
			}
			fmt.Printf("Waiting up to %s for the connection to work (Ctrl-C to stop)…\n", wait)
			if waitReachable(ctx, vmIP, wait) {
				fmt.Printf("✓ Programs started from %s can now reach the VM.\n", app.Label())
				return nil
			}
			return fmt.Errorf("still blocked after %s — run 'marina local-network' again once the switch is changed", wait)
		},
	}
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Do not open System Settings")
	cmd.Flags().DurationVar(&wait, "wait", 2*time.Minute, "How long to wait for the connection to work after opening System Settings (0 to not wait)")
	return cmd
}

// localNetworkAdvice is the fix, in words. buggy means macOS already says the
// app is allowed: the switch must be turned off and on for macOS to apply it.
func localNetworkAdvice(app localnet.App, buggy bool) string {
	name := app.Name
	if name == "" {
		name = "your terminal app"
	}
	if buggy {
		return fmt.Sprintf(`macOS already lists %s as allowed but does not apply it (a macOS bug).
Fix: in %s,
turn %s OFF, then ON again. It takes effect at once; no restart needed.`, name, localnet.SettingsPath, name)
	}
	return fmt.Sprintf(`Fix: in %s,
turn %s ON. If it is not listed, click + and add %s.
If it is already on, turn it off and on again.
Alternatives: run the command from Terminal.app, or use a cluster created by marina v0.3.18+
(its kubeconfig uses the routed address, which macOS does not police).`,
		localnet.SettingsPath, name, orDefault(app.Path, "the app"))
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// waitReachable polls until the VM answers or the wait runs out.
func waitReachable(ctx context.Context, ip string, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if localnet.Probe(ctx, ip, 22).Reachable {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
	}
	return false
}
