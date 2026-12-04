package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bcollard/marina/internal/guest"
	"github.com/bcollard/marina/internal/kind"
	"github.com/spf13/cobra"
)

func newImageCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "image",
		Short: "Prepare container images for the clusters",
	}
	cmd.AddCommand(newImageAmd64Cmd())
	return cmd
}

func newImageAmd64Cmd() *cobra.Command {
	var (
		clusters []string
		selector string
		all      bool
		force    bool
	)
	cmd := &cobra.Command{
		Use:   "amd64 <image>...",
		Short: "Run amd64-only images on the (arm64) kind nodes through Rosetta",
		Long: `Pulls the amd64 variant of each image, declares it as arm64 in the VM's
Docker image store under the same reference, and loads it into the chosen
clusters. The nodes stay native arm64; Rosetta runs the x86-64 binaries.

Requires Rosetta in the VM (vm.rosetta: true, set before the VM was created).

Pods use the loaded image only when nothing makes the kubelet pull it again:
imagePullPolicy must not be Always (the default for a :latest tag), and the
reference must be a tag, not a digest. Nodes still report
kubernetes.io/arch=arm64, so a nodeSelector or affinity on amd64 must go.
Rosetta adds memory overhead: tight memory limits may need raising.

Targets: --cluster (repeatable), -l <selector>, or --all. With none, the only
cluster is used when there is exactly one.`,
		Example: `  marina image amd64 docker.io/org/legacy-tool:1.4 --cluster dev
  marina image amd64 quay.io/org/tool:1.2 quay.io/org/agent:1.2 -l env=dev
  marina image amd64 ghcr.io/org/app:v3 --all`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runImageAmd64(cmd.Context(), args, clusters, selector, all, force)
		},
	}
	cmd.Flags().StringArrayVar(&clusters, "cluster", nil, "Load into this cluster (repeatable)")
	cmd.Flags().StringVarP(&selector, "selector", "l", "", "Load into clusters whose nodes match this label selector")
	cmd.Flags().BoolVar(&all, "all", false, "Load into every cluster")
	cmd.Flags().BoolVar(&force, "force", false, "Re-declare the amd64 variant even when the image also has an arm64 one")
	return cmd
}

func runImageAmd64(ctx context.Context, refs, clusters []string, selector string, all, force bool) error {
	for _, ref := range refs {
		if err := kind.ValidateImageRef(ref); err != nil {
			return err
		}
	}
	modes := 0
	for _, set := range []bool{len(clusters) > 0, selector != "", all} {
		if set {
			modes++
		}
	}
	if modes > 1 {
		return errors.New("use only one of --cluster, --selector and --all")
	}

	_, g, err := connectToRunningVM(ctx)
	if err != nil {
		return err
	}
	if !kind.RosettaActive(ctx, g) {
		return errors.New("rosetta is not active in the VM. Set vm.rosetta: true in the config, then re-create the VM " +
			"(marina destroy && marina up): Rosetta is attached when the VM is created")
	}

	targets, err := imageTargets(ctx, g, clusters, selector, all)
	if err != nil {
		return err
	}

	loaded := 0
	for _, ref := range refs {
		platforms, err := kind.Platforms(ctx, g, ref)
		if err != nil {
			return err
		}
		if platforms != nil && !kind.HasPlatform(platforms, "linux/amd64") {
			return fmt.Errorf("%s has no linux/amd64 variant (it has: %s)", ref, strings.Join(platforms, ", "))
		}
		if kind.HasPlatform(platforms, "linux/arm64") && !force {
			fmt.Printf("• %s already has a linux/arm64 variant: the nodes pull it natively. Skipped (--force re-declares amd64 anyway).\n", ref)
			continue
		}

		if kind.ImpliesPullAlways(ref) {
			fmt.Printf("! %s uses the latest tag: Kubernetes defaults its imagePullPolicy to Always, which re-pulls the amd64 image. Set imagePullPolicy: IfNotPresent or use a fixed tag.\n", ref)
		}
		fmt.Printf("→ %s: declaring the amd64 variant as arm64\n", ref)
		if err := kind.RedeclareAmd64(ctx, g, ref); err != nil {
			return err
		}
		for _, cl := range targets {
			fmt.Printf("  loading into %s\n", cl)
			if err := kind.LoadImage(ctx, g, cl, ref); err != nil {
				return err
			}
		}
		fmt.Printf("✓ %s\n", ref)
		loaded++
	}
	if loaded == 0 {
		return nil
	}
	if len(targets) == 0 {
		fmt.Println("No cluster targeted: the images are in the VM's Docker image store only.")
	}
	fmt.Println("Pods use the loaded image only with imagePullPolicy IfNotPresent or Never (not Always, the default for :latest).")
	return nil
}

// imageTargets resolves the clusters to load into. With no flag it picks the
// only cluster, or none when there are no clusters.
func imageTargets(ctx context.Context, g *guest.Client, clusters []string, selector string, all bool) ([]string, error) {
	switch {
	case selector != "":
		matched, err := kind.ClustersMatchingSelector(ctx, g, selector)
		if err != nil {
			return nil, err
		}
		if len(matched) == 0 {
			return nil, fmt.Errorf("no cluster matches selector %q", selector)
		}
		return matched, nil
	}

	live, err := kind.ListClusters(ctx, g)
	if err != nil {
		return nil, fmt.Errorf("listing clusters: %w", err)
	}
	switch {
	case all:
		return live, nil
	case len(clusters) > 0:
		for _, c := range clusters {
			if !slices.Contains(live, c) {
				return nil, fmt.Errorf("cluster %q does not exist", c)
			}
		}
		return clusters, nil
	case len(live) <= 1:
		return live, nil
	default:
		return nil, fmt.Errorf("%d clusters exist (%s): choose with --cluster, -l or --all", len(live), strings.Join(live, ", "))
	}
}
