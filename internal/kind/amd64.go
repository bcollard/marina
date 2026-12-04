package kind

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/bcollard/marina/internal/guest"
)

// amd64-only images on arm64 kind nodes.
//
// Emulated amd64 *nodes* do not work: containerd's seccomp probe gets EINVAL
// under Rosetta, kubelet always asks for a RuntimeDefault sandbox, and no pod
// without a privileged container starts. What works is keeping the nodes native
// and declaring the amd64 image as arm64: kubelet and containerd see a
// matching image, and Rosetta (registered with binfmt_misc's F flag, so it
// reaches nested container namespaces) runs the x86-64 binaries. seccomp stays
// on: runc builds an aarch64 filter, and Rosetta's syscalls are aarch64.
//
// The re-declaration is a BuildKit build of `FROM --platform=linux/amd64 <ref>`
// for --platform linux/arm64: no RUN step, so nothing executes; BuildKit takes
// the amd64 layers and writes the target platform into the image config.

// imageRefRE is the charset of a docker image reference with a tag. Digests
// ("@sha256:…") are rejected separately: the image is re-tagged under the
// original reference, and a digest cannot name a different image.
var imageRefRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._\-/:]*[a-zA-Z0-9_.\-]$`)

// clusterNameRE is the charset kind accepts for a cluster name.
var clusterNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.\-]*$`)

// ValidateImageRef rejects references that cannot be re-declared or that are
// unsafe to put on a shell command line.
func ValidateImageRef(ref string) error {
	if strings.Contains(ref, "@") {
		return fmt.Errorf("image %q is pinned by digest; use a tag instead (the re-declared image gets a new digest, so a digest reference would never match it)", ref)
	}
	if !imageRefRE.MatchString(ref) {
		return fmt.Errorf("invalid image reference %q", ref)
	}
	return nil
}

// ImpliesPullAlways reports whether ref has no tag or the latest tag, for which
// Kubernetes defaults imagePullPolicy to Always.
func ImpliesPullAlways(ref string) bool {
	last := ref[strings.LastIndex(ref, "/")+1:]
	i := strings.LastIndex(last, ":")
	return i < 0 || last[i+1:] == "latest"
}

// RosettaActive reports whether Rosetta is registered with binfmt_misc in the VM.
func RosettaActive(ctx context.Context, g *guest.Client) bool {
	out, err := g.Run(ctx, "test -e /proc/sys/fs/binfmt_misc/rosetta && echo yes || echo no")
	return err == nil && strings.TrimSpace(out) == "yes"
}

// Platforms returns the os/arch pairs ref is published for, read from the
// registry. It returns nil (and no error) for a single-platform manifest: the
// platform is then in the image config, which the build checks anyway.
func Platforms(ctx context.Context, g *guest.Client, ref string) ([]string, error) {
	out, err := g.Run(ctx, fmt.Sprintf("docker buildx imagetools inspect --raw '%s'", ref))
	if err != nil {
		return nil, fmt.Errorf("inspecting %s in its registry: %w", ref, err)
	}
	return parsePlatforms([]byte(out))
}

func parsePlatforms(raw []byte) ([]string, error) {
	var idx struct {
		Manifests []struct {
			Platform *struct {
				OS           string `json:"os"`
				Architecture string `json:"architecture"`
				Variant      string `json:"variant"`
			} `json:"platform"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, fmt.Errorf("parsing manifest: %w", err)
	}
	var out []string
	for _, m := range idx.Manifests {
		// Attestation manifests carry unknown/unknown.
		if m.Platform == nil || m.Platform.OS == "unknown" {
			continue
		}
		p := m.Platform.OS + "/" + m.Platform.Architecture
		if m.Platform.Variant != "" {
			p += "/" + m.Platform.Variant
		}
		out = append(out, p)
	}
	return out, nil
}

// HasPlatform reports whether platforms contains os/arch (any variant).
func HasPlatform(platforms []string, osArch string) bool {
	for _, p := range platforms {
		if p == osArch || strings.HasPrefix(p, osArch+"/") {
			return true
		}
	}
	return false
}

// redeclareScript builds the amd64 variant of ref as an arm64 image tagged ref
// in the VM's Docker image store, then checks the result. --pull resolves the
// amd64 variant from the registry even when a tag of another architecture is
// already local (a plain `docker pull --platform` is a no-op then).
// Provenance and SBOM attestations are off: they would turn the result into an
// index, which `kind load` does not import cleanly.
func redeclareScript(ref string) string {
	return fmt.Sprintf(`set -euo pipefail
ref='%[1]s'
printf 'FROM --platform=linux/amd64 %%s\n' "$ref" |
  docker buildx build --quiet --pull --platform linux/arm64 \
    --provenance=false --sbom=false --load -t "$ref" - >/dev/null
arch=$(docker image inspect -f '{{.Architecture}}' "$ref")
if [ "$arch" != "arm64" ]; then
  echo "re-declared image reports architecture $arch, expected arm64" >&2
  exit 1
fi
`, ref)
}

// RedeclareAmd64 makes ref's amd64 variant available in the VM's Docker image
// store as an arm64 image under the same reference.
func RedeclareAmd64(ctx context.Context, g *guest.Client, ref string) error {
	if err := ValidateImageRef(ref); err != nil {
		return err
	}
	if _, err := g.Run(ctx, "docker buildx version"); err != nil {
		return fmt.Errorf("docker buildx is not available in the VM: %w", err)
	}
	// Run, not RunScript: as the lima user, so a `docker login` made in the VM
	// (marina shell docker login …) covers private registries.
	if _, err := g.Run(ctx, "bash -c "+shellQuote(redeclareScript(ref))); err != nil {
		return fmt.Errorf("re-declaring %s as arm64: %w", ref, err)
	}
	return nil
}

// LoadImage copies ref from the VM's Docker image store into every node of cluster.
func LoadImage(ctx context.Context, g *guest.Client, cluster, ref string) error {
	if err := ValidateImageRef(ref); err != nil {
		return err
	}
	if !clusterNameRE.MatchString(cluster) {
		return fmt.Errorf("invalid cluster name %q", cluster)
	}
	if _, err := g.Run(ctx, fmt.Sprintf("kind load docker-image '%s' --name '%s'", ref, cluster)); err != nil {
		return fmt.Errorf("loading %s into cluster %s: %w", ref, cluster, err)
	}
	return nil
}

// shellQuote wraps s in single quotes for sh.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
