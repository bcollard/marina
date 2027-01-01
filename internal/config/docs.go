package config

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Option documentation: the single source for the comments in a generated
// config file (WriteDefaultConfig), config.example.yaml (RenderDocumented),
// `marina config annotate` (Annotate) and `marina config explain` (Explain).
// TestEveryOptionDocumented fails when a yaml field has no entry here.

// OptionDoc documents one config key.
type OptionDoc struct {
	// Path is the dotted key, e.g. "network.dns.ingress". Fields of list items
	// use "[]": "registries.mirrors[].username".
	Path string
	// Banner, on a top-level key, is the section title drawn above it.
	Banner string
	// Doc is the description, one comment line per line.
	Doc string
	// Set: the generated file writes the key with its default value. Unset
	// keys appear commented out (Example), so their default keeps being
	// computed on every load — that is what lets cpus/memory follow the Mac.
	Set bool
	// Example is the YAML shown commented out (unset keys), or extra
	// commented lines after the value (set keys).
	Example string
	// Default describes the default for `config explain` when it is not a
	// plain value ("3/4 of the Mac's cores").
	Default string
	// value renders the YAML value (scalar, or a block for lists) from the
	// defaulted config; nil for mappings and item fields.
	value func(d *Config) string
}

func q(s string) string {
	out, _ := yaml.Marshal(s)
	return strings.TrimSpace(string(out))
}

func boolStr(b *bool) string {
	if b != nil && *b {
		return "true"
	}
	return "false"
}

// OptionDocs lists every documented key in file order.
func OptionDocs() []OptionDoc {
	return []OptionDoc{
		{Path: "vm", Banner: "VM", Set: true},
		{Path: "vm.name", Set: true, Doc: "Lima instance name. The Docker socket is ~/.<name>.docker.sock.",
			value: func(d *Config) string { return q(d.VM.Name) }},
		{Path: "vm.cpus", Default: "3/4 of the Mac's cores, at least 2 (10 cores -> 8)",
			Doc:     "vCPUs. Leave unset to follow the Mac running marina: 3/4 of its cores\n(10 cores -> 8). Set it to pin a value; `marina up` warns if it exceeds the Mac.",
			Example: "cpus: 8"},
		{Path: "vm.memory", Default: "half the Mac's RAM, at least 2GiB (32GiB -> 16GiB)",
			Doc:     "VM memory. Leave unset to follow the Mac: half its RAM\n(16GiB -> 8GiB, 32GiB -> 16GiB, 64GiB -> 32GiB).",
			Example: `memory: "16GiB"`},
		{Path: "vm.disk", Set: true,
			Doc:   "Root disk: the OS, Docker metadata and volumes. Images live on imageDisk.\nSparse: it takes only what it holds. Grow it later with `marina disk resize <size>`.",
			value: func(d *Config) string { return q(d.VM.Disk) }},
		{Path: "vm.imageDisk", Set: true,
			Doc:   "Persistent image store: a separate disk mounted over /var/lib/containerd, so\nkindest/node, the mirrors' images and images you built survive `marina destroy`.\nApplies when the disk is created. Grow an existing one with\n`marina down && marina disk resize-image <size> && marina up`.",
			value: func(d *Config) string { return q(d.VM.ImageDisk) }},
		{Path: "vm.rosetta", Default: "false",
			Doc:     "Rosetta 2 for amd64 containers (Apple Silicon). Needs Rosetta on the Mac:\n`softwareupdate --install-rosetta`. amd64-only images: `marina image amd64`.",
			Example: "rosetta: true"},
		{Path: "vm.mounts", Set: true,
			Doc:     "Mac directories shared into the VM (virtiofs), each at the same absolute path.\nThat is what makes `docker run -v ~/projects/x:/x` work: dockerd runs in the VM.\nA path not listed here does not fail: the container gets an empty directory.\n`marina up` offers a VM restart to apply a change.",
			Example: "mounts:\n  - location: \"~/projects\"   # \"~\" is expanded; must exist\n    writable: true           # default false",
			value:   func(d *Config) string { return "[]" }},
		{Path: "vm.mounts[].location", Doc: "Mac directory to share (\"~\" is expanded). Must exist."},
		{Path: "vm.mounts[].writable", Default: "false", Doc: "Let the VM write to it."},
		{Path: "vm.mounts[].mountPoint", Default: "the same path as location",
			Doc: "Path in the VM. A different path breaks `docker run -v <Mac path>`."},
		{Path: "vm.caCerts", Default: "none",
			Doc:     "Extra CAs to trust: a proxy that intercepts TLS, a private registry.\nInstalled in the VM, every registry mirror and every kind node.",
			Example: "caCerts:\n  files: [\"~/corp-root-ca.pem\"]"},
		{Path: "vm.caCerts.files", Doc: "PEM files, one or more certificates each."},

		{Path: "network", Banner: "Networking", Set: true},
		{Path: "network.kindBridgeCIDR", Set: true,
			Doc:   "Subnet of the Docker network \"kind\" shared by every cluster. Must be an IPv4 /16.\nmacOS routes it to the VM, so LoadBalancer IPs are reachable from the Mac.\nx.y.255.50 is the VM's routed address (kubeconfigs, published ports),\nx.y.255.52/.53 the local DNS containers, x.y.<num>.* cluster <num>'s LoadBalancers.",
			value: func(d *Config) string { return q(d.Network.KindBridgeCIDR) }},
		{Path: "network.disablePortMirroring", Default: "true",
			Doc:     "true: kubeconfigs use the VM's routed address (https://172.30.255.50:700N), reached\nthrough the host route. Not blocked by macOS Local Network Privacy. Lima's port\nmirroring to 127.0.0.1 is off, so other Lima VMs running kind don't collide.\nfalse: kubeconfigs use https://127.0.0.1:700N; for when the host route can't be\nset up (a VPN claiming 172.16.0.0/12). Existing clusters keep their address.",
			Example: "disablePortMirroring: true"},
		{Path: "network.proxy", Default: "the Mac's system proxy",
			Doc:     "HTTP(S) proxy for dockerd, the registry mirrors and the kind nodes. Leave it out:\nmarina already uses the Mac's system proxy. no_proxy is computed (kind network,\ncluster subnets, mirror names); noProxy is added to it.",
			Example: "proxy:\n  http:  \"http://proxy.corp:3128\"\n  https: \"http://proxy.corp:3128\"\n  noProxy: [\"*.corp.example\"]"},
		{Path: "network.proxy.http", Doc: "Proxy for http:// requests."},
		{Path: "network.proxy.https", Doc: "Proxy for https:// requests."},
		{Path: "network.proxy.noProxy", Doc: "Hosts, domains or CIDRs added to the computed no_proxy."},
		{Path: "network.proxy.inheritFromHost", Default: "true",
			Doc: "Use the Mac's system proxy when http/https are unset."},
		{Path: "network.dns", Set: true,
			Doc: "Local DNS: every LoadBalancer Service resolves as\n<service>.<namespace>.<cluster>.<domain> from the Mac, the VM and pods.\nmarina runs CoreDNS + etcd on the kind network, ExternalDNS in each cluster, and\nwrites /etc/resolver/<domain> on the Mac (sudo once)."},
		{Path: "network.dns.enabled", Set: true, Doc: "false removes all of it on the next `marina up`.",
			value: func(d *Config) string { return boolStr(d.Network.DNS.Enabled) }},
		{Path: "network.dns.domain", Set: true,
			Doc:   "Zone for the names. Not a bare TLD, not .local. .internal is reserved for\nprivate use; keep a subdomain of it, other tools use .internal names too.",
			value: func(d *Config) string { return q(d.Network.DNS.Domain) }},
		{Path: "network.dns.nameTemplate", Set: true,
			Doc:   "Automatic name of a Service, relative to <cluster>.<domain> (fields .Name\n.Namespace .Labels .Annotations). Add another name to a Service with the\nannotation external-dns.kubernetes.io/hostname.",
			value: func(d *Config) string { return q(d.Network.DNS.NameTemplate) }},
		{Path: "network.dns.aliasTemplate", Set: true,
			Doc:   "Second automatic name, one label under <cluster>.<domain>, so the cluster's\nwildcard certificate covers it: nginx in default gets nginx-default.<cluster>.<domain>,\ntrusted for HTTPS. \"\" turns it off. New clusters; `marina dns attach <cluster>`\nfor existing ones. A Service whose alias passes 63 characters gets none.",
			value: func(d *Config) string { return q(d.DNSAliasTemplate()) }},
		{Path: "network.dns.ingress", Set: true,
			Doc:   "Also give DNS names to Ingress hosts, at the ingress controller's IP.\nOff by default: every Ingress would also get <ingress>.<ns>.<cluster>.<domain>.\nNew clusters; `marina dns attach <cluster>` for existing ones.",
			value: func(d *Config) string { return boolStr(d.Network.DNS.Ingress) }},
		{Path: "network.dns.gatewayAPI", Set: true,
			Doc:   "Also give DNS names to HTTPRoute hostnames, at their Gateway's address (ExternalDNS\nsource gateway-httproute). Needs the Gateway API CRDs in the cluster when ExternalDNS\nis installed. Off by default, like ingress: the templates also name each HTTPRoute.\nNew clusters; `marina dns attach <cluster>` for existing ones.",
			value: func(d *Config) string { return boolStr(d.Network.DNS.GatewayAPI) }},
		{Path: "network.dns.tls", Set: true,
			Doc: "Local CA: a root in ~/.marina/pki/<domain>/ trusted by the Mac (sudo once),\nlimited to .<domain>; per cluster, the Secret default/marina-wildcard-tls for\n*.<cluster>.<domain>, and a marina-ca ClusterIssuer when cert-manager is installed.\nA wildcard covers one label: app.<cluster>.<domain>, not <svc>.<ns>.<cluster>.<domain>."},
		{Path: "network.dns.tls.enabled", Set: true,
			Doc:   "false stops issuing certificates; `marina ca untrust` removes the Mac's trust.",
			value: func(d *Config) string { return boolStr(d.Network.DNS.TLS.Enabled) }},

		{Path: "kind", Banner: "Kind clusters", Set: true},
		{Path: "kind.nodeVersion", Set: true,
			Doc:   "kindest/node image for new clusters. Matched to the kind CLI in the VM: another\ntag is unsupported and can make cluster creation fail or hang.",
			value: func(d *Config) string { return q(d.Kind.NodeVersion) }},
		{Path: "kind.metalLBVersion", Set: true, Doc: "MetalLB version installed in every cluster.",
			value: func(d *Config) string { return q(d.Kind.MetalLBVersion) }},
		{Path: "kind.customDnsResolvers", Set: true,
			Doc:     "DNS zones the clusters' CoreDNS forwards to given resolvers, for new clusters.",
			Example: "customDnsResolvers:\n  - domain: \"corp.internal\"\n    resolvers: [\"10.0.0.53\"]",
			value:   func(d *Config) string { return "[]" }},
		{Path: "kind.customDnsResolvers[].domain", Doc: "Zone to forward."},
		{Path: "kind.customDnsResolvers[].resolvers", Default: "[8.8.8.8, 8.8.4.4]", Doc: "Resolver IPs."},
		{Path: "kind.autoMergeKubeconfig", Default: "true",
			Doc:     "Merge a new cluster's context into ~/.kube/config.",
			Example: "autoMergeKubeconfig: true"},
		{Path: "kind.autoRemoveKubeconfig", Default: "true",
			Doc:     "Remove a deleted cluster's context from ~/.kube/config.",
			Example: "autoRemoveKubeconfig: true"},

		{Path: "registries", Banner: "Registries", Set: true},
		{Path: "registries.cacheStorage", Default: "host",
			Doc:     "Where the mirrors cache images. host: ~/.marina/registry-cache on the Mac,\nkept across `marina destroy`. guest: inside the VM, lost on destroy.",
			Example: "cacheStorage: host"},
		{Path: "registries.mirrors", Set: true,
			Doc:   "Pull-through caches in the VM that every cluster (and `docker pull`) uses.\n[] disables them. A name must not be a hostname (no \".\" or \":\").",
			value: renderMirrors},
		{Path: "registries.mirrors[].name", Doc: "Container name, e.g. registry-quayio. Not a hostname."},
		{Path: "registries.mirrors[].port", Doc: "Port in the VM and on the kind network."},
		{Path: "registries.mirrors[].remoteURL", Doc: "Upstream registry."},
		{Path: "registries.mirrors[].username", Doc: "Upstream credentials, e.g. Docker Hub against rate limits."},
		{Path: "registries.mirrors[].password", Doc: "Password or access token for username."},
	}
}

func renderMirrors(d *Config) string {
	var b strings.Builder
	for i, m := range d.Registries.Mirrors {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "- name: %s\n  port: %d\n  remoteURL: %s\n", q(m.Name), m.Port, q(m.RemoteURL))
		if m.Name == "registry-dockerio" {
			b.WriteString("  # Docker Hub credentials, against rate limits:\n  # username: \"your-username\"\n  # password: \"your-access-token\"\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// DocFor returns the entry for a dotted path ("[]" or "[N]" for list items).
func DocFor(path string) (OptionDoc, bool) {
	p := normalizeDocPath(path)
	for _, o := range OptionDocs() {
		if strings.EqualFold(o.Path, p) {
			return o, true
		}
	}
	return OptionDoc{}, false
}

func normalizeDocPath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '[' {
			j := strings.IndexByte(p[i:], ']')
			if j > 0 {
				b.WriteString("[]")
				i += j
				continue
			}
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

func commentLines(text, indent string) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	for _, l := range strings.Split(text, "\n") {
		if l == "" {
			b.WriteString(indent + "#\n")
		} else {
			b.WriteString(indent + "# " + l + "\n")
		}
	}
	return b.String()
}

func indentBlock(text, indent string) string {
	var b strings.Builder
	for _, l := range strings.Split(text, "\n") {
		if l == "" {
			b.WriteString("\n")
		} else {
			b.WriteString(indent + l + "\n")
		}
	}
	return b.String()
}

const documentedHeader = "# marina configuration. Edit, then run `marina up` to apply.\n" +
	"# Reference: " + ConfigDocsURL + "\n" +
	"# A commented-out key shows an option left at its default. `marina config explain <key>`\n" +
	"# describes one option; `marina config annotate` adds these comments to an older file.\n"

// RenderDocumented returns the default config as a fully commented YAML file.
// d must be defaulted (applyDefaults).
func RenderDocumented(d *Config) string {
	var b strings.Builder
	b.WriteString(documentedHeader)
	prevDepth := -1
	var unset []string // keys shown commented out: their sub-keys are in the example
	for _, o := range OptionDocs() {
		if strings.Contains(o.Path, "[]") || slices.ContainsFunc(unset, func(u string) bool {
			return strings.HasPrefix(o.Path, u+".")
		}) {
			continue
		}
		if !o.Set {
			unset = append(unset, o.Path)
		}
		depth := strings.Count(o.Path, ".")
		indent := strings.Repeat("  ", depth)
		key := o.Path[strings.LastIndexByte(o.Path, '.')+1:]
		if o.Banner != "" {
			b.WriteString("\n" + banner(o.Banner) + "\n")
		} else if depth <= prevDepth || o.Doc != "" && prevDepth != depth-1 {
			b.WriteString("\n")
		}
		prevDepth = depth
		b.WriteString(commentLines(o.Doc, indent))
		if !o.Set {
			b.WriteString(commentLines(o.Example, indent))
			continue
		}
		switch {
		case o.value == nil:
			b.WriteString(indent + key + ":\n")
		default:
			v := o.value(d)
			if strings.Contains(v, "\n") {
				b.WriteString(indent + key + ":\n" + indentBlock(v, indent+"  "))
			} else {
				b.WriteString(indent + key + ": " + v + "\n")
			}
			if o.Example != "" {
				b.WriteString(commentLines(o.Example, indent))
			}
		}
	}
	return b.String()
}

func banner(title string) string {
	s := "# ── " + title + " "
	return s + strings.Repeat("─", max(3, 80-len([]rune(s))))
}

// Explain describes one option for `marina config explain`.
func Explain(path string) (string, error) {
	o, ok := DocFor(path)
	if !ok {
		return "", fmt.Errorf("unknown config key %q (run `marina config explain` for the list)", path)
	}
	var b strings.Builder
	b.WriteString(o.Path + "\n\n")
	if o.Doc != "" {
		for _, l := range strings.Split(o.Doc, "\n") {
			b.WriteString("  " + l + "\n")
		}
	}
	def := o.Default
	if def == "" && o.value != nil {
		d := &Config{}
		applyDefaults(d)
		def = o.value(d)
		if strings.Contains(def, "\n") {
			def = "\n" + indentBlock(def, "    ")
			def = strings.TrimRight(def, "\n")
		}
	}
	if def != "" {
		b.WriteString("\n  Default: " + def + "\n")
	}
	if o.Example != "" {
		b.WriteString("\n  Example:\n" + strings.TrimRight(indentBlock(o.Example, "    "), "\n") + "\n")
	}
	return b.String(), nil
}

// ExplainIndex lists every key with the first line of its description.
func ExplainIndex() string {
	var b strings.Builder
	w := 0
	for _, o := range OptionDocs() {
		w = max(w, len(o.Path))
	}
	for _, o := range OptionDocs() {
		first, _, _ := strings.Cut(o.Doc, "\n")
		if first == "" {
			first = o.Banner
		}
		fmt.Fprintf(&b, "%-*s  %s\n", w, o.Path, first)
	}
	return b.String()
}

// Comments WriteDefaultConfig wrote before v0.3.19: Annotate replaces them
// instead of keeping them as the user's own.
const (
	oldHeader          = "# marina configuration — edit to customise"
	oldNodeVersionNote = "# ⚠ nodeVersion is matched to the kind CLI bundled in the VM."
)

// Annotate adds the option comments to an existing config file and returns
// the new text. It only inserts comment lines: every existing line, value and
// comment stays as it is. A key that already has a comment above it keeps
// it. Options the file leaves out are shown commented out, above the next key
// present (or after the last one). Running it again changes nothing.
func Annotate(data []byte) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return "", fmt.Errorf("parsing config: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return "", fmt.Errorf("config is not a YAML mapping")
	}
	a := &annotator{
		lines:    strings.Split(strings.TrimRight(string(data), "\n"), "\n"),
		raw:      trimLines(string(data)),
		defaults: &Config{},
		drop:     map[int]bool{},
		insert:   map[int][]string{},
	}
	applyDefaults(a.defaults)
	a.mapping(doc.Content[0], "", OptionDocs())
	return a.render(), nil
}

type annotator struct {
	lines    []string // the file, 0-based
	raw      string   // trimLines of the file, to spot blocks already present
	defaults *Config
	drop     map[int]bool     // 0-based lines to remove (old generated comments)
	insert   map[int][]string // blocks to insert before a 0-based line (len(lines) = at the end)
}

// commentStart returns the first line of the comment block right above line i.
func (a *annotator) commentStart(i int) int {
	for i > 0 && strings.HasPrefix(strings.TrimSpace(a.lines[i-1]), "#") {
		i--
	}
	return i
}

func lastLine(n *yaml.Node) int {
	l := n.Line
	for _, c := range n.Content {
		l = max(l, lastLine(c))
	}
	return l
}

func (a *annotator) mapping(m *yaml.Node, prefix string, docs []OptionDoc) {
	present := map[string]*yaml.Node{}
	values := map[string]*yaml.Node{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		present[m.Content[i].Value] = m.Content[i]
		values[m.Content[i].Value] = m.Content[i+1]
	}
	var pending []string
	var last *yaml.Node
	lastKeyName := ""
	for _, o := range docs {
		parent, key := "", o.Path
		if i := strings.LastIndexByte(o.Path, '.'); i >= 0 {
			parent, key = o.Path[:i], o.Path[i+1:]
		}
		if parent != prefix || strings.Contains(o.Path, "[]") {
			continue
		}
		k, ok := present[key]
		if !ok {
			example := o.Example
			if example == "" && o.value != nil {
				if v := o.value(a.defaults); !strings.Contains(v, "\n") {
					example = key + ": " + v
				}
			}
			if example != "" {
				block := commentLines(o.Doc, "") + commentLines(example, "")
				if !strings.Contains(a.raw, trimLines(strings.TrimRight(block, "\n"))) {
					pending = append(pending, block)
				}
			}
			continue
		}
		indent := strings.Repeat(" ", k.Column-1)
		line := k.Line - 1
		start := a.commentStart(line)
		existing := strings.TrimSpace(strings.Join(a.lines[start:line], "\n"))
		if strings.HasPrefix(existing, oldNodeVersionNote) {
			for i := start; i < line; i++ {
				a.drop[i] = true
			}
			existing = ""
		}
		for _, p := range pending {
			a.insert[start] = append(a.insert[start], indentComment(p, indent))
		}
		pending = nil
		if existing == "" {
			block := commentLines(o.Doc, indent)
			if o.Banner != "" {
				block = banner(o.Banner) + "\n"
			}
			if block != "" {
				a.insert[start] = append(a.insert[start], block)
			}
		}
		last, lastKeyName = k, key
		if v := values[key]; v.Kind == yaml.MappingNode {
			a.mapping(v, o.Path, docs)
		}
	}
	if len(pending) > 0 && last != nil {
		end := lastLine(values[lastKeyName]) // 1-based last line = 0-based line after it
		indent := strings.Repeat(" ", last.Column-1)
		for _, p := range pending {
			a.insert[end] = append(a.insert[end], indentComment(p, indent))
		}
	}
}

func indentComment(block, indent string) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimRight(block, "\n"), "\n") {
		b.WriteString(indent + l + "\n")
	}
	return b.String()
}

func (a *annotator) render() string {
	var out []string
	add := func(block string) {
		// Blank line before a block, unless it opens a mapping ("dns:" above
		// it) or follows a blank line already.
		if n := len(out); n > 0 {
			prev := strings.TrimSpace(out[n-1])
			if prev != "" && !strings.HasSuffix(prev, ":") || strings.HasPrefix(block, "# ──") && prev != "" {
				out = append(out, "")
			}
		}
		out = append(out, strings.Split(strings.TrimRight(block, "\n"), "\n")...)
	}
	// Header: replace the old generated one, or add it.
	first := 0
	if len(a.lines) > 0 && strings.HasPrefix(a.lines[0], oldHeader) {
		for first < len(a.lines) && strings.HasPrefix(strings.TrimSpace(a.lines[first]), "#") {
			first++
		}
	}
	if !strings.Contains(a.raw, trimLines(strings.TrimRight(documentedHeader, "\n"))) {
		out = append(out, strings.Split(strings.TrimRight(documentedHeader, "\n"), "\n")...)
	}
	headerEnd := len(out)
	for i := first; i <= len(a.lines); i++ {
		for _, b := range a.insert[i] {
			add(b)
		}
		if i == len(a.lines) {
			break
		}
		if a.drop[i] {
			continue
		}
		if i == first && headerEnd > 0 && len(out) == headerEnd && strings.TrimSpace(a.lines[i]) != "" {
			out = append(out, "") // one blank line between the header and the file
		}
		out = append(out, a.lines[i])
	}
	return strings.Join(out, "\n") + "\n"
}

func trimLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.Join(lines, "\n")
}
