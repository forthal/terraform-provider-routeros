package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	api "github.com/go-routeros/routeros/v3"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The list probe (-list-probe) finds out on a test router which arguments
// take a list. The syntax says so only for some (X[,X*]): an address, a
// prefix or an interface is described the same whether the argument takes
// one or several. So the probe writes values on an item of the menu and asks
// RouterOS scripting for the type of what it stored (array for a list). It
// writes what it saw to listsDir/<version>.txt, which -check reads like the
// syntax dumps.
//
// It changes the router: it adds disabled items to empty menus and changes
// arguments of existing items (restoring them afterwards). It runs only on a
// CHR on 127.0.0.1 (make testenv-up), never on a real router.
const listsDir = "tools/schema_changes/lists"

// Paths the probe leaves alone: what keeps the test router reachable and
// running, and users.
var probeSkipPaths = map[string]bool{
	"/ip/service": true, "/user": true, "/user/group": true, "/user/settings": true, "/ip/ssh": true,
	"/certificate": true, "/system/routerboard/settings": true, "/system/reboot": true, "/system/watchdog": true,
}

// listObservation is what the probe saw for one argument.
type listObservation string

const (
	obsList   listObservation = "list"   // one value stored as an array
	obsSingle listObservation = "single" // each value taken alone, the two refused or not kept
	// Each value taken alone and the two kept, read as text: a list kept as
	// text, or one value that may hold commas.
	obsBoth listObservation = "both"
	// The probe could not tell: no item, no sample value the router takes.
	obsUnknown listObservation = "unknown"
)

// probeRouter runs API sentences on the test router: the rows of the reply
// (!re) and the attributes of its !done.
type probeRouter interface {
	run(ctx context.Context, sentence ...string) ([]map[string]string, map[string]string, error)
}

// apiRouter is a probeRouter over the RouterOS API (go-routeros, as the
// syntax dump). A command runs to its end even when the probe is stopped,
// so that what it changed can be put back; one the router does not answer
// within timeout closes the connection (go-routeros cannot cancel a command
// and keep the connection), and every command after it fails: lost says why.
type apiRouter struct {
	c       *api.Client
	timeout time.Duration
	lost    error
}

func (a *apiRouter) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	if a.lost != nil {
		return nil, nil, a.lost
	}
	r, err := callOrClose(a.timeout, func() (*api.Reply, error) { return a.c.RunArgs(sentence) },
		func() { a.c.Close() })
	if errors.Is(err, errNoAnswer) {
		a.lost = fmt.Errorf("%s: %w", sentence[0], err)
		return nil, nil, a.lost
	}
	if err != nil {
		return nil, nil, err
	}
	rows := make([]map[string]string, 0, len(r.Re))
	for _, re := range r.Re {
		rows = append(rows, re.Map)
	}
	done := map[string]string{}
	if r.Done != nil {
		done = r.Done.Map
	}
	return rows, done, nil
}

// errNoAnswer is the error of a call that did not end within its timeout.
var errNoAnswer = errors.New("no answer from the router, connection closed")

// callOrClose runs call; when it has not returned within timeout, it runs
// closeConn, which must make call return, and returns errNoAnswer.
func callOrClose[T any](timeout time.Duration, call func() (T, error), closeConn func()) (T, error) {
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := call()
		done <- result{v, err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r := <-done:
		return r.v, r.err
	case <-timer.C:
		closeConn()
		<-done
		var zero T
		return zero, fmt.Errorf("%w (%s)", errNoAnswer, timeout)
	}
}

// prober probes one router. Arguments it could not put back are kept in
// failedRestores and reported at the end.
type prober struct {
	r              probeRouter
	failedRestores []string
}

// probeTarget is the item of a menu the probe changes.
type probeTarget struct {
	path, id string            // id "" for a menu without items (/ip/dns)
	values   map[string]string // the item before the probe
	created  bool
	setup    []string // items added for it (path id), removed after it
}

func (t *probeTarget) idArgs() []string {
	if t.id == "" {
		return nil
	}
	return []string{"=.id=" + t.id}
}

var (
	reMissing = regexp.MustCompile(`missing value\(s\) of argument\(s\) ([\w.,-]+)|missing =([\w.-]+)=`)
	reArgWord = regexp.MustCompile(`[a-z][a-z0-9-]*`)
)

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
	"/interface/pppoe-client": {nil, map[string]string{"interface": "ether2"}},
	"/ipv6/address":           {nil, map[string]string{"interface": "ether2", "address": "2001:db8::1/64"}},
	"/queue/simple":           {nil, map[string]string{"target": "192.0.2.1/32"}},
	"/queue/tree":             {nil, map[string]string{"parent": "global"}},
	"/interface/vxlan":        {nil, map[string]string{"vni": "100", "group": "239.0.0.1", "interface": "ether2"}},
	"/routing/filter/rule":    {nil, map[string]string{"chain": "t012-probe", "rule": "accept"}},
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

func sentence(cmd string, args map[string]string) []string {
	out := []string{cmd}
	for _, k := range slices.Sorted(maps.Keys(args)) {
		out = append(out, "="+k+"="+args[k])
	}
	return out
}

// add adds an item and returns its id.
func (p *prober) add(ctx context.Context, path string, args map[string]string) (string, error) {
	_, done, err := p.r.run(ctx, sentence(path+"/add", args)...)
	if err != nil {
		return "", err
	}
	return done["ret"], nil
}

// target finds an item of the menu that the probe may change, or adds a
// disabled one, filling the arguments RouterOS asks for with sample values.
func (p *prober) target(ctx context.Context, path string, dump syntaxDump) (*probeTarget, error) {
	rows, _, err := p.r.run(ctx, path+"/print")
	if err != nil {
		return nil, err
	}
	if len(rows) == 1 && rows[0][".id"] == "" {
		// A menu without items: change it only when nothing in it is unsafe.
		if !safeToChange(rows[0]) {
			return nil, fmt.Errorf("%s names ether1 or is built in: left alone", path)
		}
		return &probeTarget{path: path, values: rows[0]}, nil
	}
	for _, it := range rows {
		if safeToChange(it) {
			return &probeTarget{path: path, id: it[".id"], values: it}, nil
		}
	}
	// No item to change: add one, disabled where the menu has disabled.
	args := map[string]string{}
	setup := probeSetup[path]
	var added []string
	fail := func(err error) (*probeTarget, error) {
		p.cleanup(ctx, &probeTarget{setup: added})
		return nil, err
	}
	for _, it := range setup.items {
		id, err := p.add(ctx, it.path, it.args)
		if err != nil {
			return fail(err)
		}
		added = append(added, it.path+" "+id)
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
		id, err := p.add(ctx, path, args)
		if err == nil {
			t := &probeTarget{path: path, id: id, created: true, setup: added}
			if t.values, err = p.item(ctx, t); err != nil {
				p.cleanup(ctx, t)
				return nil, err
			}
			return t, nil
		}
		// Fill the arguments the error names: "missing value(s) of
		// argument(s) a,b", or "name or regexp required".
		var need []string
		if m := reMissing.FindStringSubmatch(err.Error()); m != nil {
			need = strings.Split(m[1]+m[2], ",")
		} else {
			for _, w := range reArgWord.FindAllString(err.Error(), -1) {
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

// safeToChange is false for dynamic, default and built-in items and for
// anything on ether1, which carries the test router's management traffic.
func safeToChange(it map[string]string) bool {
	for k, v := range it {
		if v == "ether1" || (k == "dynamic" || k == "default" || k == "builtin") && v == "true" {
			return false
		}
	}
	return true
}

// cleanup removes what the probe added for a target.
func (p *prober) cleanup(ctx context.Context, t *probeTarget) {
	remove := func(path, id string) {
		if _, _, err := p.r.run(ctx, path+"/remove", "=.id="+id); err != nil {
			p.failedRestores = append(p.failedRestores, fmt.Sprintf("%s %s: not removed: %v", path, id, err))
		}
	}
	if t.created {
		remove(t.path, t.id)
	}
	for i := len(t.setup) - 1; i >= 0; i-- {
		path, id, _ := strings.Cut(t.setup[i], " ")
		remove(path, id)
	}
}

// item reads the target back from the router.
func (p *prober) item(ctx context.Context, t *probeTarget) (map[string]string, error) {
	q := []string{t.path + "/print"}
	if t.id != "" {
		q = append(q, "?.id="+t.id)
	}
	rows, _, err := p.r.run(ctx, q...)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, fmt.Errorf("%s %s: %d items read back", t.path, t.id, len(rows))
	}
	return rows[0], nil
}

// set changes one argument of the target.
func (p *prober) set(ctx context.Context, t *probeTarget, arg, value string) error {
	_, _, err := p.r.run(ctx, append(append([]string{t.path + "/set"}, t.idArgs()...), "="+arg+"="+value)...)
	return err
}

// value reads one argument of the target back from the router.
func (p *prober) value(ctx context.Context, t *probeTarget, arg string) (string, error) {
	it, err := p.item(ctx, t)
	return it[arg], err
}

// typeOf runs :typeof on an argument of the target.
func (p *prober) typeOf(ctx context.Context, t *probeTarget, arg string) (string, error) {
	cmd := fmt.Sprintf(":put [:typeof [%s get %s]]", t.path, arg)
	if t.id != "" {
		cmd = fmt.Sprintf(":put [:typeof [%s get %s %s]]", t.path, t.id, arg)
	}
	_, done, err := p.r.run(ctx, "/execute", "=script="+cmd, "=as-string=")
	return strings.TrimSpace(done["ret"]), err
}

// restore puts an argument back as it was before the probe: its old value,
// or unset (or empty, where the menu has no unset) when it had none. One it
// cannot put back is reported at the end of the probe; an unset is no
// restore of a value, it would leave the default in its place.
func (p *prober) restore(ctx context.Context, t *probeTarget, arg string) {
	old, had := t.values[arg]
	if had && old != "" {
		err := p.set(ctx, t, arg, old)
		// An item the probe added is removed after it anyway.
		if err != nil && !t.created {
			p.failedRestores = append(p.failedRestores, fmt.Sprintf("%s %s %s: not restored to %q: %v",
				t.path, t.id, arg, old, err))
		}
		return
	}
	q := []string{t.path + "/unset", "=value-name=" + arg}
	if t.id != "" {
		q = append(q, "=numbers="+t.id)
	}
	_, _, err := p.r.run(ctx, q...)
	if err == nil || t.created || p.set(ctx, t, arg, "") == nil {
		return
	}
	p.failedRestores = append(p.failedRestores, fmt.Sprintf("%s %s %s: not unset: %v", t.path, t.id, arg, err))
}

// probeArg finds out whether arg takes a list; obsUnknown, with the reason,
// when the probe could not tell (no sample value the router takes, only one
// sample, or a write RouterOS answered with success but did not make). Every
// write is read back: RouterOS may take a value and change nothing
// (connect-to of an L2TP Ethernet interface).
//
// RouterOS scripting reads a list as an array even when it holds one value
// (interface of a PPPoE client): a list. Otherwise each sample is first
// written alone, so that a refusal of "v1,v2" is the comma's and not a bad
// v2 (an address in use, a name that exists). Refused, or taken but not
// kept: one value. Kept: a list RouterOS keeps as text (dns-server of a
// DHCP network) or one value that may hold commas (endpoint-address of a
// WireGuard peer, which reads 192.0.2.1,192.0.2.2 as an array): both.
func (p *prober) probeArg(ctx context.Context, t *probeTarget, arg string, samples []string) (listObservation, string) {
	defer p.restore(context.WithoutCancel(ctx), t, arg)
	// write sets v and reads it back. RouterOS does not show some arguments
	// until another one is set (frame-types of a bridge without
	// vlan-filtering): hidden.
	write := func(v string) (got string, hidden bool, why string) {
		if err := p.set(ctx, t, arg, v); err != nil {
			return "", false, fmt.Sprintf("%s refused: %v", v, err)
		}
		it, err := p.item(ctx, t)
		if err != nil {
			return "", false, err.Error()
		}
		got, shown := it[arg]
		if shown && !holds(got, v) {
			return got, false, fmt.Sprintf("%s written, %q read back", v, got)
		}
		return got, !shown, ""
	}
	_, hidden, why := write(samples[0])
	if why != "" {
		return obsUnknown, why
	}
	if !hidden {
		if ty, err := p.typeOf(ctx, t, arg); err != nil {
			return obsUnknown, ":typeof: " + err.Error()
		} else if ty == "array" {
			return obsList, ""
		}
	}
	if len(samples) < 2 {
		return obsUnknown, "one sample value only"
	}
	one, hidden2, why := write(samples[1])
	if why != "" {
		return obsUnknown, why
	}
	if err := p.set(ctx, t, arg, samples[0]+","+samples[1]); err != nil {
		return obsSingle, "" // each value taken alone: the comma is refused
	}
	if hidden || hidden2 {
		return obsUnknown, "taken, but not shown when read back"
	}
	two, err := p.value(ctx, t, arg)
	switch {
	case err != nil:
		return obsUnknown, err.Error()
	case holds(two, samples[0]) && holds(two, samples[1]):
		return obsBoth, ""
	case two == one || two == samples[0] || two == samples[1]:
		// Taken but not made, or made as one of the values: one value.
		return obsSingle, ""
	}
	return obsUnknown, fmt.Sprintf("%s,%s written, %q read back", samples[0], samples[1], two)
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
		if !routerObjects[w] { // a name of an item: kept for the objects below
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
			if c != "ether1" && c != "lo" && (routerObjects[c] || routerInterfaces[c]) {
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
	numeric := reNumeric.FindString(version)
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

// needsProbe is true for an attribute only the probe can tell is a list or
// one value: a list attribute, or a string the syntax describes as an
// address, a prefix, the name of an item, the singular of the argument, or
// only the first part of a compound value (which may be a list as well:
// gateway of a DHCP network), without saying it is a list.
func needsProbe(attr *schema.Schema, t rosType) bool {
	switch attr.Type {
	case schema.TypeList, schema.TypeSet:
		_, ok := attr.Elem.(*schema.Schema)
		return ok && !t.Unknown && !t.List // a list the syntax shows needs no probe
	case schema.TypeString:
		return !t.List && !t.Bool && !t.Unknown && (t.Part || !t.Time && (t.Other || t.Plural))
	}
	return false
}

// listProbeCmd probes the test router of make testenv-env (API on
// 127.0.0.1, a CHR) and writes what it saw to listsDir/<version>.txt. With
// a filter only those paths are probed and the rest of the file is kept;
// without, the file is written anew.
func listProbeCmd(filter string) error {
	port := os.Getenv("ROS_TEST_API_PORT")
	if port == "" {
		return fmt.Errorf(`no test router: eval "$(make -s testenv-env NAME=...)" first`)
	}
	user := os.Getenv("ROS_USERNAME")
	if user == "" {
		user = "admin"
	}
	// Ctrl-C stops the probe after the argument it is on, which it puts back
	// first; a second Ctrl-C quits at once and leaves the router as it is.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	go func() {
		select {
		case <-sig:
			signal.Stop(sig)
			log.Print("stopping after the current argument (Ctrl-C again quits at once, the router left as it is)")
			cancel()
		case <-ctx.Done():
		}
	}()
	c, err := api.DialContext(ctx, "127.0.0.1:"+port, user, os.Getenv("ROS_PASSWORD"))
	if err != nil {
		return err
	}
	defer c.Close()
	router := &apiRouter{c: c, timeout: 2 * time.Minute}
	p := &prober{r: router}
	rows, _, err := p.r.run(ctx, "/system/resource/print")
	if err != nil || len(rows) != 1 {
		return fmt.Errorf("version of the router: %v", err)
	}
	if b := rows[0]["board-name"]; b != "CHR" && !strings.HasPrefix(b, "CHR ") { // CHR QEMU Standard PC (...)
		// A tunnel to a real router is on 127.0.0.1 too.
		return fmt.Errorf("the router is a %s, not a CHR: the probe changes the router, it runs only on a test router",
			rows[0]["board-name"])
	}
	version, _, _ := strings.Cut(rows[0]["version"], " ")
	if rows[0]["architecture-name"] == "arm64" {
		version += "-arm64"
	}
	dumps, err := loadSyntaxDumps(syntaxDir)
	if err != nil {
		return err
	}
	dump, ok := dumps[version]
	if !ok {
		return fmt.Errorf("no syntax dump of RouterOS %s: run -syntax-dump first", version)
	}
	file := filepath.Join(listsDir, version+".txt")
	seen, why, err := listsKept(file, filter) // why an argument is unknown
	if err != nil {
		return err
	}
	cands := probeCandidates(dump, version)
	var paths []string
	for path := range cands {
		if filter == "" || strings.HasPrefix(path, filter) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	var unprobed []string
	for _, path := range paths {
		if ctx.Err() != nil || router.lost != nil {
			break
		}
		t, err := p.target(ctx, path, dump)
		if err != nil {
			unprobed = append(unprobed, fmt.Sprintf("%s: no item to probe (%v)", path, err))
			for _, cand := range cands[path] {
				seen[path+" "+cand.arg], why[path+" "+cand.arg] = obsUnknown, fmt.Sprintf("no item to probe (%v)", err)
			}
			continue
		}
		for _, cand := range cands[path] {
			if ctx.Err() != nil {
				break
			}
			a, _ := dump.get(path, cand.arg)
			samples := sampleValues(cand.arg, a)
			obs, reason := obsUnknown, "no sample value"
			if len(samples) > 0 {
				obs, reason = p.probeArg(ctx, t, cand.arg, samples)
			}
			if obs == obsUnknown {
				unprobed = append(unprobed, fmt.Sprintf("%s %s: no verdict (%s)", path, cand.arg, reason))
				why[path+" "+cand.arg] = reason
			}
			seen[path+" "+cand.arg] = obs
		}
		p.cleanup(context.WithoutCancel(ctx), t)
		log.Printf("%s: %d argument(s)", path, len(cands[path]))
	}
	if router.lost != nil {
		return fmt.Errorf("%v, nothing written; %s", router.lost, restoreReport(p.failedRestores))
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("stopped (%v), nothing written; %s", err, restoreReport(p.failedRestores))
	}
	if err := os.MkdirAll(listsDir, 0o755); err != nil {
		return err
	}
	if err := writeLists(file, version, seen, why); err != nil {
		return err
	}
	log.Printf("wrote %s; no verdict:", file)
	for _, u := range unprobed {
		log.Printf("  %s", u)
	}
	if len(p.failedRestores) > 0 {
		return errors.New(restoreReport(p.failedRestores))
	}
	return nil
}

// listsKept is what -list-probe keeps of the file it rewrites: with a
// filter the verdicts of the other paths, without one nothing. A file that
// cannot be read stops the probe, which would otherwise drop the other paths.
func listsKept(file, filter string) (map[string]listObservation, map[string]string, error) {
	seen, why := map[string]listObservation{}, map[string]string{}
	if filter == "" {
		return seen, why, nil
	}
	old, oldWhy, err := loadListsWhy(file)
	if errors.Is(err, fs.ErrNotExist) {
		return seen, why, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("%w: fix the file, or probe every path (no -f)", err)
	}
	for k, v := range old {
		if !strings.HasPrefix(k, filter) {
			seen[k] = v
			if w, ok := oldWhy[k]; ok {
				why[k] = w
			}
		}
	}
	return seen, why, nil
}

// restoreReport says what the probe could not put back on the router.
func restoreReport(failed []string) string {
	if len(failed) == 0 {
		return "everything the probe changed was put back"
	}
	return fmt.Sprintf("%d change(s) of the probe not put back, the router differs from before:\n  %s",
		len(failed), strings.Join(failed, "\n  "))
}

func writeLists(file, version string, seen map[string]listObservation, why map[string]string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Arguments of RouterOS %s that take a list (list) or one value (single), as the\n", version)
	b.WriteString("# list probe saw them on a test router (go run ./tools/schema_changes -list-probe);\n")
	b.WriteString("# both: each value taken, the two kept (a list kept as text, or a value that may\n")
	b.WriteString("# hold commas); unknown: the probe could not tell, and why.\n")
	for _, k := range slices.Sorted(maps.Keys(seen)) {
		line := fmt.Sprintf("%s %s", k, seen[k])
		if w := why[k]; seen[k] == obsUnknown && w != "" {
			line += " # " + strings.Join(strings.Fields(w), " ")
		}
		b.WriteString(line + "\n")
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// loadLists reads a file of the list probe: "path argument verdict", for
// unknown with "# why".
func loadLists(file string) (map[string]listObservation, error) {
	out, _, err := loadListsWhy(file)
	return out, err
}

func loadListsWhy(file string) (map[string]listObservation, map[string]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	out, why := map[string]listObservation{}, map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line, w, _ := strings.Cut(line, " # ")
		fl := strings.Fields(line)
		if len(fl) != 3 || !slices.Contains([]listObservation{obsList, obsSingle, obsBoth, obsUnknown},
			listObservation(fl[2])) {
			return nil, nil, fmt.Errorf("%s: bad line %q", file, line)
		}
		out[fl[0]+" "+fl[1]] = listObservation(fl[2])
		if w != "" {
			why[fl[0]+" "+fl[1]] = w
		}
	}
	return out, why, sc.Err()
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
