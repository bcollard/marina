package kind

import (
	"strings"
	"testing"
)

func TestValidateImageRef(t *testing.T) {
	ok := []string{"nginx", "nginx:1.27", "docker.io/kong/kuma-cp:2.9.0", "localhost:5000/team/app:v1", "ghcr.io/org/app_x:v1.2-rc.1"}
	for _, r := range ok {
		if err := ValidateImageRef(r); err != nil {
			t.Errorf("ValidateImageRef(%q) = %v, want nil", r, err)
		}
	}
	bad := []string{"", "nginx@sha256:abc", "nginx:1; rm -rf /", "Nginx", "nginx'", "nginx:", "$(id)"}
	for _, r := range bad {
		if err := ValidateImageRef(r); err == nil {
			t.Errorf("ValidateImageRef(%q) = nil, want an error", r)
		}
	}
	if err := ValidateImageRef("nginx@sha256:abc"); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Errorf("digest ref error should explain digests, got %v", err)
	}
}

func TestParsePlatforms(t *testing.T) {
	index := `{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[
	  {"digest":"sha256:a","platform":{"os":"linux","architecture":"amd64"}},
	  {"digest":"sha256:b","platform":{"os":"linux","architecture":"arm","variant":"v7"}},
	  {"digest":"sha256:c","platform":{"os":"unknown","architecture":"unknown"}}]}`
	got, err := parsePlatforms([]byte(index))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "linux/amd64,linux/arm/v7" {
		t.Errorf("parsePlatforms(index) = %v", got)
	}
	if !HasPlatform(got, "linux/amd64") || HasPlatform(got, "linux/arm64") || !HasPlatform(got, "linux/arm") {
		t.Errorf("HasPlatform gave wrong answers for %v", got)
	}

	single := `{"mediaType":"application/vnd.docker.distribution.manifest.v2+json","config":{"digest":"sha256:x"},"layers":[]}`
	got, err = parsePlatforms([]byte(single))
	if err != nil || got != nil {
		t.Errorf("parsePlatforms(single manifest) = %v, %v; want nil, nil", got, err)
	}
}

func TestImpliesPullAlways(t *testing.T) {
	cases := map[string]bool{
		"nginx": true, "nginx:latest": true, "localhost:5000/app": true,
		"nginx:1.27": false, "localhost:5000/app:v1": false,
	}
	for ref, want := range cases {
		if got := ImpliesPullAlways(ref); got != want {
			t.Errorf("ImpliesPullAlways(%q) = %v, want %v", ref, got, want)
		}
	}
}

func TestRedeclareScript(t *testing.T) {
	s := redeclareScript("quay.io/org/tool:1.2")
	for _, want := range []string{
		"ref='quay.io/org/tool:1.2'",
		"FROM --platform=linux/amd64 %s",
		"--platform linux/arm64",
		"--pull",
		"--provenance=false --sbom=false --load",
		`"$arch" != "arm64"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("redeclare script lacks %q:\n%s", want, s)
		}
	}
}
