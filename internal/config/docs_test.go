package config

import (
	"flag"
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var update = flag.Bool("update", false, "rewrite config.example.yaml from OptionDocs")

// yamlPaths lists every key the Config struct accepts, "[]" for list items.
func yamlPaths(t reflect.Type, prefix string, out *[]string) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if tag == "" || tag == "-" {
			continue
		}
		p := tag
		if prefix != "" {
			p = prefix + "." + tag
		}
		*out = append(*out, p)
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch ft.Kind() {
		case reflect.Struct:
			yamlPaths(ft, p, out)
		case reflect.Slice:
			if e := ft.Elem(); e.Kind() == reflect.Struct {
				yamlPaths(e, p+"[]", out)
			}
		}
	}
}

func TestEveryOptionDocumented(t *testing.T) {
	var paths []string
	yamlPaths(reflect.TypeOf(Config{}), "", &paths)
	known := map[string]bool{}
	for _, p := range paths {
		known[p] = true
		if _, ok := DocFor(p); !ok {
			t.Errorf("config key %q has no OptionDocs entry", p)
		}
	}
	for _, o := range OptionDocs() {
		if !known[o.Path] {
			t.Errorf("OptionDocs entry %q is not a config key", o.Path)
		}
	}
}

func defaulted() *Config {
	d := &Config{}
	applyDefaults(d)
	return d
}

func TestRenderedConfigLoadsAsDefaults(t *testing.T) {
	var got Config
	if err := yaml.Unmarshal([]byte(RenderDocumented(defaulted())), &got); err != nil {
		t.Fatal(err)
	}
	applyDefaults(&got)
	g, _ := yaml.Marshal(&got)
	w, _ := yaml.Marshal(defaulted())
	if string(g) != string(w) {
		t.Errorf("rendered config loads as\n%s\nwant the defaults\n%s", g, w)
	}
}

func TestRenderedConfigPinsNoHostValues(t *testing.T) {
	out := RenderDocumented(defaulted())
	for _, k := range []string{"\n  cpus:", "\n  memory:"} {
		if strings.Contains(out, k) {
			t.Errorf("generated config sets %q: it must stay host-scaled (commented out)", strings.TrimSpace(k))
		}
	}
}

func TestExampleFileUpToDate(t *testing.T) {
	const path = "../../config.example.yaml"
	want := RenderDocumented(defaulted())
	if *update {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("config.example.yaml is stale: run go test ./internal/config -run TestExampleFileUpToDate -update")
	}
}

const userConfig = `vm:
  name: work
  cpus: 6
  # my own note
  disk: "50GiB"
  mounts:
    - location: "~/src"
      writable: true
kind:
  # ⚠ nodeVersion is matched to the kind CLI bundled in the VM.
  # Changing it is UNSUPPORTED.
  nodeVersion: "v1.37.0"
registries:
  mirrors:
    - name: "registry-dockerio"
      port: 5030
      remoteURL: "https://registry-1.docker.io"
      username: "me"
`

func TestAnnotate(t *testing.T) {
	out, err := Annotate([]byte(userConfig))
	if err != nil {
		t.Fatal(err)
	}
	var before, after Config
	_ = yaml.Unmarshal([]byte(userConfig), &before)
	if err := yaml.Unmarshal([]byte(out), &after); err != nil {
		t.Fatalf("annotated config does not parse: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(before, after) {
		t.Errorf("annotate changed values:\n%s", out)
	}
	for _, want := range []string{
		"# my own note\n  disk:",           // the user's comment wins
		"# vCPUs.",                         // set key gets its doc
		"# rosetta: true",                  // absent key shown commented out
		"# ── Kind clusters",               // section banner
		"# kindest/node image for new",     // old generated note replaced
		"# Also give DNS names to Ingress", // absent mapping's children not added
	} {
		if want == "# Also give DNS names to Ingress" {
			if strings.Contains(out, want) {
				t.Errorf("annotate documented children of an absent key")
			}
			continue
		}
		if !strings.Contains(out, want) {
			t.Errorf("annotated config lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "UNSUPPORTED") {
		t.Errorf("old nodeVersion note kept:\n%s", out)
	}
	again, err := Annotate([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if again != out {
		t.Errorf("annotate is not idempotent:\n--- once\n%s\n--- twice\n%s", out, again)
	}
}

func TestExplain(t *testing.T) {
	out, err := Explain("network.dns.ingress")
	if err != nil || !strings.Contains(out, "Ingress hosts") || !strings.Contains(out, "Default: false") {
		t.Errorf("explain network.dns.ingress = %q, %v", out, err)
	}
	if out, err := Explain("registries.mirrors[2].username"); err != nil || !strings.Contains(out, "credentials") {
		t.Errorf("explain list item = %q, %v", out, err)
	}
	if out, _ := Explain("vm.cpus"); !strings.Contains(out, "3/4") {
		t.Errorf("explain vm.cpus lacks the host-scaled default: %q", out)
	}
	if _, err := Explain("vm.nope"); err == nil {
		t.Error("explain of an unknown key succeeded")
	}
}
