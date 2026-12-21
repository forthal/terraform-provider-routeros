package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The list probe (-list-probe) finds out on a test router which arguments
// take a list. The syntax says so only for some (X[,X*]): an address, a
// prefix or an interface is described the same whether the argument takes
// one or several. So the probe sets two values, "v1,v2", on an item of the
// menu and asks the router for the type of what it stored: RouterOS
// scripting gives "array" for a list. It writes what it saw to
// listsDir/<version>.txt, which -check reads like the syntax dumps.
//
// It changes the router: it adds disabled items to empty menus and changes
// arguments of existing items (restoring them afterwards). Run it only on a
// disposable test router (make testenv-up), never on a real one.
const listsDir = "tools/schema_changes/lists"

// Paths the probe leaves alone: what the test router needs to stay
// reachable, and users.
var probeSkipPaths = map[string]bool{
	"/ip/service": true, "/user": true, "/user/group": true, "/user/settings": true, "/ip/ssh": true,
	"/certificate": true, "/system/routerboard/settings": true, "/system/reboot": true,
}

// listObservation is what the probe saw for one argument.
type listObservation string

const (
	obsList   listObservation = "list"   // two values stored as an array
	obsSingle listObservation = "single" // one value taken, two refused
	// One value read as one, two taken: a list kept as text, or one value
	// that may hold commas.
	obsBoth listObservation = "both"
)

// restClient talks to the REST API of the test router.
type restClient struct {
	base, user, password string
	http                 *http.Client
}

func newRestClient() (*restClient, error) {
	url := os.Getenv("ROS_HOSTURL")
	if url == "" {
		return nil, fmt.Errorf(`no test router: eval "$(make -s testenv-env NAME=...)" first`)
	}
	if !strings.HasPrefix(url, "https://127.0.0.1:") && !strings.HasPrefix(url, "http://127.0.0.1:") {
		return nil, fmt.Errorf("ROS_HOSTURL %s: the probe changes the router, it runs only on a test router on 127.0.0.1", url)
	}
	user := os.Getenv("ROS_USERNAME")
	if user == "" {
		user = "admin"
	}
	return &restClient{
		base: strings.TrimRight(url, "/") + "/rest", user: user, password: os.Getenv("ROS_PASSWORD"),
		http: &http.Client{Timeout: time.Minute, Transport: &http.Transport{
			// The test router has a self-signed certificate.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		}},
	}, nil
}

// do sends a request and decodes the answer into out; a RouterOS error
// comes back as an error with its message.
func (c *restClient) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.user, c.password)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var e struct{ Message, Detail string }
		_ = json.Unmarshal(b, &e)
		return fmt.Errorf("%s %s: %s %s", method, path, e.Message, e.Detail)
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

// typeOf runs :typeof on an argument of an item (id "" for a menu without
// items, such as /ip/dns).
func (c *restClient) typeOf(ctx context.Context, path, id, arg string) (string, error) {
	cmd := fmt.Sprintf(":put [:typeof [%s get %s]]", path, arg)
	if id != "" {
		cmd = fmt.Sprintf(":put [:typeof [%s get %s %s]]", path, id, arg)
	}
	var out struct {
		Ret string `json:"ret"`
	}
	err := c.do(ctx, http.MethodPost, "/execute", map[string]string{"script": cmd, "as-string": ""}, &out)
	return strings.TrimSpace(out.Ret), err
}

// probeTarget is the item of a menu the probe changes.
type probeTarget struct {
	path, id string
	values   map[string]any // the item before the probe
	created  bool
	setup    []string // items added for it (path/id), removed after it
}

var reMissing = regexp.MustCompile(`missing value\(s\) of argument\(s\) ([\w.,-]+)|missing =([\w.-]+)=`)

// probeSetup lists items some menus need before the probe can add one of
// theirs (a BGP connection needs an instance), and the arguments that name
// them. They are added before the menu is probed and removed after it.
var probeSetup = map[string]struct {
	items []probeItem
	args  map[string]string
}{
	"/routing/bgp/connection": {[]probeItem{bgpInstance}, map[string]string{"instance": "t012-probe"}},
	"/routing/bgp/evpn":       {[]probeItem{bgpInstance}, map[string]string{"instance": "t012-probe"}},
	"/routing/bgp/vpn":        {[]probeItem{bgpInstance}, map[string]string{"instance": "t012-probe"}},
	"/routing/ospf/area":      {[]probeItem{ospfInstance}, map[string]string{"instance": "t012-probe"}},
	"/routing/ospf/area/range": {[]probeItem{ospfInstance, ospfArea},
		map[string]string{"area": "t012-probe", "prefix": "192.0.2.0/24"}},
	"/routing/ospf/interface-template": {[]probeItem{ospfInstance, ospfArea}, map[string]string{"area": "t012-probe"}},
	"/ip/ipsec/identity":               {[]probeItem{ipsecPeer}, map[string]string{"peer": "t012-probe"}},
	"/ip/ipsec/policy":                 {[]probeItem{ipsecPeer}, map[string]string{"peer": "t012-probe", "tunnel": "yes"}},
	"/interface/bridge/port":           {nil, map[string]string{"bridge": "bridge", "interface": "ether4"}},
	"/interface/bridge/vlan":           {nil, map[string]string{"bridge": "bridge", "vlan-ids": "100"}},
	"/interface/wireguard/peers": {nil, map[string]string{"interface": "wg1",
		"public-key": "yGXQ7Y0p9ny/nrfx4z8dQ7S0mUHkV79+oF5yCkuGSQ4="}},
	"/ipv6/address":        {nil, map[string]string{"interface": "ether2", "address": "2001:db8::1/64"}},
	"/queue/simple":        {nil, map[string]string{"target": "192.0.2.1/32"}},
	"/queue/tree":          {nil, map[string]string{"parent": "global"}},
	"/interface/vxlan":     {nil, map[string]string{"vni": "100", "group": "239.0.0.1", "interface": "ether2"}},
	"/routing/filter/rule": {nil, map[string]string{"chain": "t012-probe", "rule": "accept"}},
	"/interface/wifi/security/multi-passphrase": {nil, map[string]string{"passphrase": "t012-probe-secret"}},
	"/user-manager/profile-limitation": {[]probeItem{umProfile, umLimitation},
		map[string]string{"profile": "t012-probe", "limitation": "t012-probe"}},
}

type probeItem struct {
	path string
	args map[string]string
}

var (
	bgpInstance  = probeItem{"/routing/bgp/instance", map[string]string{"name": "t012-probe", "as": "65000"}}
	ospfInstance = probeItem{"/routing/ospf/instance", map[string]string{"name": "t012-probe"}}
	ospfArea     = probeItem{"/routing/ospf/area", map[string]string{"name": "t012-probe", "instance": "t012-probe"}}
	ipsecPeer    = probeItem{"/ip/ipsec/peer", map[string]string{"name": "t012-probe", "address": "192.0.2.1/32"}}
	umProfile    = probeItem{"/user-manager/profile", map[string]string{"name": "t012-probe"}}
	umLimitation = probeItem{"/user-manager/limitation", map[string]string{"name": "t012-probe"}}
)

// target finds an item of the menu that the probe may change, or adds a
// disabled one, filling the arguments RouterOS asks for with sample values.
func (c *restClient) target(ctx context.Context, path string, dump syntaxDump) (*probeTarget, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	var one map[string]any
	if json.Unmarshal(raw, &one) == nil {
		return &probeTarget{path: path, values: one}, nil // a menu without items
	}
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	for _, it := range items {
		if safeToChange(it) {
			return &probeTarget{path: path, id: fmt.Sprint(it[".id"]), values: it}, nil
		}
	}
	// No item to change: add one, disabled where the menu has disabled.
	args := map[string]string{}
	setup := probeSetup[path]
	var added []string
	fail := func(err error) (*probeTarget, error) {
		c.cleanup(ctx, &probeTarget{setup: added})
		return nil, err
	}
	for _, it := range setup.items {
		var created map[string]any
		if err := c.do(ctx, http.MethodPut, it.path, it.args, &created); err != nil {
			return fail(err)
		}
		added = append(added, it.path+"/"+fmt.Sprint(created[".id"]))
	}
	for k, v := range setup.args {
		args[k] = v
	}
	if _, ok := dump.get(path, "disabled"); ok {
		args["disabled"] = "yes"
	}
	if _, ok := dump.get(path, "comment"); ok {
		args["comment"] = "t012-probe"
	}
	if _, ok := dump.get(path, "name"); ok {
		args["name"] = "t012-probe"
	}
	for range 8 {
		var created map[string]any
		err := c.do(ctx, http.MethodPut, path, args, &created)
		if err == nil {
			id := fmt.Sprint(created[".id"])
			var it map[string]any
			if err := c.do(ctx, http.MethodGet, path+"/"+id, nil, &it); err != nil {
				return fail(err)
			}
			return &probeTarget{path: path, id: id, values: it, created: true, setup: added}, nil
		}
		// Fill the arguments the error names: "missing value(s) of
		// argument(s) a,b", or "name or regexp required".
		var need []string
		if m := reMissing.FindStringSubmatch(err.Error()); m != nil {
			need = strings.Split(m[1]+m[2], ",")
		} else {
			for _, w := range regexp.MustCompile(`[a-z][a-z0-9-]*`).FindAllString(err.Error(), -1) {
				if _, ok := dump.get(path, w); ok && args[w] == "" {
					need = append(need, w)
				}
			}
		}
		if len(need) == 0 {
			return fail(err)
		}
		for _, arg := range need {
			a, ok := dump.get(path, arg)
			if !ok {
				return fail(err)
			}
			s := sampleValues(arg, a)
			if len(s) == 0 {
				return fail(fmt.Errorf("%w (no sample value for %s)", err, arg))
			}
			args[arg] = s[0]
		}
	}
	return fail(fmt.Errorf("%s: could not add an item", path))
}

// safeToChange is false for dynamic and default items and for anything on
// ether1, which carries the test router's management traffic.
func safeToChange(it map[string]any) bool {
	for k, v := range it {
		s := fmt.Sprint(v)
		if s == "ether1" || (k == "dynamic" && s == "true") || (k == "default" && s == "true") ||
			(k == "builtin" && s == "true") {
			return false
		}
	}
	return true
}

func (c *restClient) cleanup(ctx context.Context, t *probeTarget) {
	if t.created {
		if err := c.do(ctx, http.MethodDelete, t.path+"/"+t.id, nil, nil); err != nil {
			log.Printf("  %s: could not remove the probe's item %s: %v", t.path, t.id, err)
		}
	}
	for i := len(t.setup) - 1; i >= 0; i-- {
		if err := c.do(ctx, http.MethodDelete, t.setup[i], nil, nil); err != nil {
			log.Printf("  could not remove the probe's item %s: %v", t.setup[i], err)
		}
	}
}

// set changes one argument of the target.
func (c *restClient) set(ctx context.Context, t *probeTarget, arg, value string) error {
	if t.id == "" {
		return c.do(ctx, http.MethodPost, t.path+"/set", map[string]string{arg: value}, nil)
	}
	return c.do(ctx, http.MethodPatch, t.path+"/"+t.id, map[string]string{arg: value}, nil)
}

// restore puts an argument back as it was before the probe.
func (c *restClient) restore(ctx context.Context, t *probeTarget, arg string) {
	if v, ok := t.values[arg]; ok {
		if err := c.set(ctx, t, arg, fmt.Sprint(v)); err == nil {
			return
		}
	}
	body := map[string]string{"value-name": arg}
	if t.id != "" {
		body["numbers"] = t.id
	}
	_ = c.do(ctx, http.MethodPost, t.path+"/unset", body, nil)
}

// probeArg finds out whether arg takes a list; ok is false when the probe
// could not tell (no sample value the router takes, only one sample, or a
// write RouterOS answered with success but did not make). Every write is
// read back: RouterOS may take a value and change nothing (connect-to of an
// L2TP Ethernet interface).
// RouterOS scripting reads a list as an array even when it holds one value
// (interface of a PPPoE client): that is a list. An argument that refuses
// two values, or takes them and keeps the old value, takes one. One that
// keeps both values but reads one value as a scalar is either a list
// RouterOS keeps as text (dns-server of a DHCP network) or one value that
// may hold commas (endpoint-address of a WireGuard peer, which reads
// 192.0.2.1,192.0.2.2 as an array): both.
func (c *restClient) probeArg(ctx context.Context, t *probeTarget, arg string, samples []string) (listObservation, bool) {
	defer c.restore(ctx, t, arg)
	if err := c.set(ctx, t, arg, samples[0]); err != nil {
		return "", false
	}
	one, err := c.value(ctx, t, arg)
	if err != nil || !holds(one, samples[0]) {
		return "", false // not written, or written in a form the probe cannot match
	}
	if ty, err := c.typeOf(ctx, t.path, t.id, arg); err != nil {
		return "", false
	} else if ty == "array" {
		return obsList, true
	}
	if len(samples) < 2 {
		return "", false
	}
	if err := c.set(ctx, t, arg, samples[0]+","+samples[1]); err != nil {
		return obsSingle, true
	}
	two, err := c.value(ctx, t, arg)
	switch {
	case err != nil:
		return "", false
	case two == one:
		return obsSingle, true // taken, but not made
	case holds(two, samples[0]) && holds(two, samples[1]):
		return obsBoth, true
	}
	return "", false
}

// value reads one argument of the target back from the router.
func (c *restClient) value(ctx context.Context, t *probeTarget, arg string) (string, error) {
	path := t.path
	if t.id != "" {
		path += "/" + t.id
	}
	var item map[string]any
	if err := c.do(ctx, http.MethodGet, path, nil, &item); err != nil {
		return "", err
	}
	return fmt.Sprint(item[arg]), nil
}

// holds tells whether a value read back holds a sample written, as RouterOS
// may write it in other case (MAC addresses).
func holds(value, sample string) bool {
	return strings.Contains(strings.ToLower(value), strings.ToLower(sample))
}

// Sample values for the list probe, by what the syntax describes.
var probeSamples = []struct {
	match   *regexp.Regexp
	samples []string
}{
	{regexp.MustCompile(`MAC address|AB\[:`), []string{"02:00:00:00:01:01", "02:00:00:00:01:02"}},
	{regexp.MustCompile(`IPv6 prefix|IPv6/0\.\.128|Ipv6Prefix`), []string{"2001:db8:1::/64", "2001:db8:2::/64"}},
	{regexp.MustCompile(`A\.B\.C\.D/M|IPv4/0\.\.32|Address/Mask|Address\[/Prefix\]|Prefix`), []string{"192.0.2.0/24", "198.51.100.0/24"}},
	{regexp.MustCompile(`IPv6 address`), []string{"2001:db8::1", "2001:db8::2"}},
	{regexp.MustCompile(`A\.B\.C\.D|IPv4 address|IP address`), []string{"192.0.2.1", "192.0.2.2"}},
	{regexp.MustCompile(`ether1 \| ether2|ether2 \| ether3|Interface`), []string{"ether2", "ether3"}},
	{regexp.MustCompile(`time interval`), []string{"10s", "20s"}},
	{regexp.MustCompile(`string value`), []string{"t012a", "t012b"}},
}

// sampleValues returns two values the argument may take, or none.
func sampleValues(arg string, a argSyntax) []string {
	t := classify(arg, a)
	var out []string
	for _, w := range t.Words {
		if !routerObjects[w] {
			out = append(out, w)
		}
	}
	if len(out) >= 2 {
		return out[:2]
	}
	// Names of other items the console completes (interfaces, profiles).
	var objects []string
	for _, style := range []string{"none", "obj-dynamic"} {
		for _, c := range a.Completion[style] {
			if c != "ether1" && c != "lo" && routerObjects[c] {
				objects = append(objects, c)
			}
		}
	}
	if len(objects) >= 1 && len(out) == 0 && len(t.Ints) == 0 {
		return objects[:min(2, len(objects))]
	}
	for _, r := range t.Ints {
		lo := max(r.Min, 1)
		if lo+1 <= r.Max {
			return []string{strconv.FormatInt(lo, 10), strconv.FormatInt(lo+1, 10)}
		}
	}
	var text strings.Builder
	for _, n := range a.Syntax {
		text.WriteString(n.Symbol + " " + n.Text + "\n")
	}
	for _, s := range probeSamples {
		if s.match.MatchString(text.String()) {
			return s.samples
		}
	}
	return out
}

// probeCandidate is one provider attribute to probe.
type probeCandidate struct {
	tf, arg string
	attr    *schema.Schema
}

// probeCandidates lists, per path, the provider attributes the probe tries:
// lists and sets, and strings that are not free text, yes/no or a time.
func probeCandidates(dump syntaxDump, version string) map[string][]probeCandidate {
	numeric := regexp.MustCompile(`^\d+(\.\d+)*`).FindString(version)
	out := map[string][]probeCandidate{}
	seen := map[string]bool{}
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		if !strings.HasPrefix(path, "/") || path == "/path" || probeSkipPaths[path] {
			continue
		}
		for tf, mt := range providerArgs(res.Schema, routeros.AttributeDrift(numeric, path)) {
			a, ok := dump.get(path, mt)
			if !ok || seen[path+" "+mt] {
				continue
			}
			attr := attrSchema(res.Schema, tf)
			t := classify(mt, a)
			switch attr.Type {
			case schema.TypeList, schema.TypeSet:
				if _, ok := attr.Elem.(*schema.Schema); !ok {
					continue
				}
			case schema.TypeString:
				if t.Bool || t.Unknown || (t.Time && !t.Part) || (t.String && !t.Part && !t.Plural && !t.Other) {
					continue
				}
			default:
				continue
			}
			seen[path+" "+mt] = true
			out[path] = append(out[path], probeCandidate{tf, mt, attr})
		}
	}
	return out
}

// listProbeCmd probes the test router of make testenv-env and writes what
// it saw to listsDir/<version>.txt.
func listProbeCmd(filter string) error {
	c, err := newRestClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	var res struct {
		Version string `json:"version"`
	}
	if err := c.do(ctx, http.MethodGet, "/system/resource", nil, &res); err != nil {
		return err
	}
	version, _, _ := strings.Cut(res.Version, " ")
	dumps, err := loadSyntaxDumps(syntaxDir)
	if err != nil {
		return err
	}
	dump, ok := dumps[version]
	if !ok {
		return fmt.Errorf("no syntax dump of RouterOS %s: run -syntax-dump first", version)
	}
	file := filepath.Join(listsDir, version+".txt")
	seen, _ := loadLists(file)
	if seen == nil {
		seen = map[string]listObservation{}
	}
	cands := probeCandidates(dump, version)
	paths := make([]string, 0, len(cands))
	for p := range cands {
		if filter == "" || strings.HasPrefix(p, filter) {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	var unprobed []string
	for _, path := range paths {
		t, err := c.target(ctx, path, dump)
		if err != nil {
			unprobed = append(unprobed, fmt.Sprintf("%s: no item to probe (%v)", path, err))
			continue
		}
		for _, cand := range cands[path] {
			a, _ := dump.get(path, cand.arg)
			samples := sampleValues(cand.arg, a)
			if len(samples) == 0 {
				unprobed = append(unprobed, fmt.Sprintf("%s %s: no sample value", path, cand.arg))
				continue
			}
			obs, ok := c.probeArg(ctx, t, cand.arg, samples)
			if !ok {
				unprobed = append(unprobed, fmt.Sprintf("%s %s: the router takes none of %s", path, cand.arg,
					strings.Join(samples, ", ")))
				continue
			}
			seen[path+" "+cand.arg] = obs
		}
		c.cleanup(ctx, t)
		log.Printf("%s: %d argument(s)", path, len(cands[path]))
	}
	if err := os.MkdirAll(listsDir, 0o755); err != nil {
		return err
	}
	if err := writeLists(file, version, seen); err != nil {
		return err
	}
	log.Printf("wrote %s; not probed:", file)
	for _, u := range unprobed {
		log.Printf("  %s", u)
	}
	return nil
}

func writeLists(file, version string, seen map[string]listObservation) error {
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	fmt.Fprintf(&b, "# Arguments of RouterOS %s that take a list (list) or one value (single), as the\n", version)
	b.WriteString("# list probe saw them on a test router (go run ./tools/schema_changes -list-probe);\n")
	b.WriteString("# both: one value read as one value, two values taken (a list kept as text, or a\n")
	b.WriteString("# value that may hold commas).\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s %s\n", k, seen[k])
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// loadLists reads a file of the list probe: "path argument list|single".
func loadLists(file string) (map[string]listObservation, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]listObservation{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fl := strings.Fields(line)
		if len(fl) != 3 || (fl[2] != string(obsList) && fl[2] != string(obsSingle) && fl[2] != string(obsBoth)) {
			return nil, fmt.Errorf("%s: bad line %q", file, line)
		}
		out[fl[0]+" "+fl[1]] = listObservation(fl[2])
	}
	return out, sc.Err()
}

// loadAllLists reads the probe results of every version in listsDir.
func loadAllLists(dir string) (map[string]map[string]listObservation, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]listObservation{}
	for _, f := range files {
		l, err := loadLists(f)
		if err != nil {
			return nil, err
		}
		out[strings.TrimSuffix(filepath.Base(f), ".txt")] = l
	}
	return out, nil
}
