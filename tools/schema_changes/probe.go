package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net"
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
// CHR on 127.0.0.1 (make testenv-up), or on a real test router named with
// -hardware (hardware.go).
const listsDir = "tools/schema_changes/lists"

// Paths the probe leaves alone: what keeps the test router reachable and
// running, and users.
var probeSkipPaths = map[string]bool{
	"/ip/service": true, "/user": true, "/user/group": true, "/user/settings": true, "/ip/ssh": true,
	"/certificate": true, "/system/routerboard/settings": true, "/system/reboot": true, "/system/watchdog": true,
}

// hardwareSkip is what the probe leaves alone on a real router (-hardware):
// power out of a port (PoE, power-cycle) could feed or cut a device on its
// cable. A CHR has none of it.
func hardwareSkip(path, arg string) bool {
	if *hardware == "" {
		return false
	}
	return path == "/interface/ethernet/poe" ||
		path == "/interface/ethernet" && (strings.HasPrefix(arg, "poe-") || strings.HasPrefix(arg, "power-cycle-"))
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
	json           bool         // print takes .json (RouterOS 7.26+)
	samples        []sampleLine // samples.txt
}

// probeTarget is the item of a menu the probe changes.
type probeTarget struct {
	path, id string            // id "" for a menu without items (/ip/dns)
	values   map[string]string // the item before the probe
	created  bool
	setup    []string       // items added for it (path id), removed after it
	json     map[string]any // the item in print .json (7.26+), before the probe
}

func (t *probeTarget) idArgs() []string {
	if t.id == "" {
		return nil
	}
	return []string{"=.id=" + t.id}
}

var (
	// The refusals of a value given twice seen on 7.24-7.26 ("port ether2
	// multiple times", "each interface can appear only once", "pool has
	// overlapping ranges", "duplicate interface"); not "does not exist".
	reDuplicate = regexp.MustCompile(`(?i)multiple times|only once|overlapping|duplicate|already`)
	reMissing   = regexp.MustCompile(`missing value\(s\) of argument\(s\) ([\w.,-]+)|missing =([\w.-]+)=`)
	reRequired  = regexp.MustCompile(`(?:^|: )([a-z][\w.-]*) required$`)
	reArgWord   = regexp.MustCompile(`[a-z][a-z0-9-]*`)
)

// missingArgs reads the arguments an add refused to go without from its
// error: "missing =name=", "missing value(s) of argument(s) a,b" and "X
// required" name them for sure; otherwise arguments of the menu the error
// mentions that are not set yet ("name or regexp required") are only
// needed here, not proven required.
func missingArgs(err error, path string, dump syntaxDump, args map[string]string) (names []string, sure bool) {
	msg := err.Error()
	if m := reMissing.FindStringSubmatch(msg); m != nil {
		return strings.Split(m[1]+m[2], ","), true
	}
	if m := reRequired.FindStringSubmatch(msg); m != nil {
		if _, ok := dump.get(path, m[1]); ok && args[m[1]] == "" {
			return []string{m[1]}, true
		}
	}
	for _, w := range reArgWord.FindAllString(msg, -1) {
		if _, ok := dump.get(path, w); ok && args[w] == "" && !slices.Contains(names, w) {
			names = append(names, w)
		}
	}
	return names, false
}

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
	// A container needs a veth and an image; without internet the add is
	// taken and the image waits to download. Mounts need device-mode
	// container (make testenv-up DEVICE_MODE=container).
	"/container": {[]probeItem{containerVeth}, map[string]string{"interface": "t012-probe-ct",
		"remote-image": "library/busybox", "root-dir": "t012-probe-ct"}},
	"/container/mounts":      {nil, map[string]string{"list": "t012-probe", "dst": "/data"}},
	"/tool/netwatch":         {nil, map[string]string{"host": "192.0.2.1", "type": "https"}},
	"/interface/bonding":     {nil, map[string]string{"slaves": "ether3"}},
	"/interface/list/member": {nil, map[string]string{"list": "list", "interface": "ether3"}},
	// The name of a logging action takes letters and digits only, and the
	// disk target wants a file name of its own: a remote one needs neither.
	"/system/logging/action":   {nil, map[string]string{"name": "t012probe", "target": "remote", "remote": "192.0.2.1"}},
	"/interface/vxlan/vteps":   {[]probeItem{vxlanVtep}, map[string]string{"interface": "t012-probe-vx", "remote-ip": "192.0.2.1"}},
	"/ip/dns/forwarders":       {nil, map[string]string{"dns-servers": "192.0.2.1"}},
	"/ipv6/pool":               {nil, map[string]string{"prefix": "2001:db8::/48", "prefix-length": "64"}},
	"/certificate/scep-server": {nil, map[string]string{"path": "/scep/t012-probe", "ca-cert": "ssl"}},
	"/ip/dns/adlist":           {[]probeItem{adlistFile}, map[string]string{"file": "t012-probe-adlist.txt"}},
	// A virtual AP on the first radio of a real router (-hardware).
	"/interface/wireless": {nil, map[string]string{"master-interface": "wlan1", "mode": "ap-bridge"}},
	"/interface/wifi":     {nil, map[string]string{"master-interface": "wifi1"}},
	// ZeroTier (ARM only) has the instance zt1 once its package is there.
	"/zerotier/controller": {nil, map[string]string{"instance": "zt1"}},
	"/zerotier/interface":  {nil, map[string]string{"instance": "zt1", "network": "8056c2e21c000001"}},
}

// probeExtras lists items the probe adds before it probes a menu, whether
// the menu has an item to change or not, and removes after: the second value
// of a reference (a second pool for next-pool), so that one sample is not
// all the probe can write. They are named t012-extra*, never the target.
var probeExtras = map[string][]probeItem{
	"/ip/pool":                 extraPools,
	"/ip/hotspot":              extraPools,
	"/ip/hotspot/user/profile": extraPools,
	"/ip/ipsec/mode-config":    extraPools,
	"/ip/firewall/mangle":      extraTables,
	"/ipv6/firewall/mangle":    extraTables,
	"/interface/wireguard": {
		{"/interface/bridge", map[string]string{"name": "t012-extra-vrf1"}},
		{"/interface/bridge", map[string]string{"name": "t012-extra-vrf2"}},
		{"/ip/vrf", map[string]string{"name": "t012-extra1", "interfaces": "t012-extra-vrf1"}},
		{"/ip/vrf", map[string]string{"name": "t012-extra2", "interfaces": "t012-extra-vrf2"}},
	},
	"/ip/ipsec/identity": {
		{"/ip/ipsec/policy/group", map[string]string{"name": "t012-extra1"}},
		{"/ip/ipsec/policy/group", map[string]string{"name": "t012-extra2"}},
	},
	"/ip/ipsec/policy": {
		{"/ip/ipsec/proposal", map[string]string{"name": "t012-extra1"}},
		{"/ip/ipsec/proposal", map[string]string{"name": "t012-extra2"}},
	},
	"/ip/hotspot/profile": {
		{"/ip/hotspot/user/profile", map[string]string{"name": "t012-extra1"}},
		{"/ip/hotspot/user/profile", map[string]string{"name": "t012-extra2"}},
	},
	"/container": {
		{"/interface/veth", map[string]string{"name": "t012-extra1", "address": "192.0.2.21/24", "gateway": "192.0.2.1"}},
		{"/interface/veth", map[string]string{"name": "t012-extra2", "address": "192.0.2.22/24", "gateway": "192.0.2.1"}},
	},
	"/ipv6/dhcp-server": {
		{"/ipv6/dhcp-server/option", map[string]string{"name": "t012-extra1", "code": "23", "value": "'2001:db8::53'"}},
		{"/ipv6/dhcp-server/option", map[string]string{"name": "t012-extra2", "code": "24", "value": "'example.org'"}},
	},
}

var (
	extraPools = []probeItem{
		{"/ip/pool", map[string]string{"name": "t012-extra1", "ranges": "198.51.100.1-198.51.100.10"}},
		{"/ip/pool", map[string]string{"name": "t012-extra2", "ranges": "198.51.100.11-198.51.100.20"}},
	}
	extraTables = []probeItem{
		{"/routing/table", map[string]string{"name": "t012-extra1", "fib": ""}},
		{"/routing/table", map[string]string{"name": "t012-extra2", "fib": ""}},
	}
)

type probeItem struct {
	path string
	args map[string]string
}

var (
	bgpInstance  = probeItem{"/routing/bgp/instance", map[string]string{"name": "t012-probe", "as": "65000"}}
	ospfInstance = probeItem{"/routing/ospf/instance", map[string]string{"name": "t012-probe"}}
	ospfArea     = probeItem{"/routing/ospf/area", map[string]string{"name": "t012-probe", "instance": "t012-probe"}}
	// IKEv2: an identity of an IKEv1 peer takes no my-id or remote-id but auto.
	ipsecPeer = probeItem{"/ip/ipsec/peer", map[string]string{"name": "t012-probe", "address": "192.0.2.1/32",
		"exchange-mode": "ike2"}}
	containerVeth = probeItem{"/interface/veth", map[string]string{"name": "t012-probe-ct",
		"address": "192.0.2.20/24", "gateway": "192.0.2.1"}}
	vxlanVtep    = probeItem{"/interface/vxlan", map[string]string{"name": "t012-probe-vx", "vni": "101"}}
	adlistFile   = probeItem{"/file", map[string]string{"name": "t012-probe-adlist.txt", "contents": "0.0.0.0 example.com\n"}}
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
// The extra items of the menu (probeExtras) are added first either way.
func (p *prober) target(ctx context.Context, path string, dump syntaxDump) (*probeTarget, error) {
	var added []string
	fail := func(err error) (*probeTarget, error) {
		p.cleanup(ctx, &probeTarget{setup: added})
		return nil, err
	}
	for _, it := range probeExtras[path] {
		id, err := p.add(ctx, it.path, it.args)
		if err != nil {
			return fail(fmt.Errorf("extra item %s: %w", it.path, err))
		}
		added = append(added, it.path+" "+id)
	}
	rows, _, err := p.r.run(ctx, path+"/print")
	if err != nil {
		return fail(err)
	}
	if len(rows) == 1 && rows[0][".id"] == "" {
		// A menu without items: change it only when nothing in it is unsafe.
		if !safeToChange(rows[0]) {
			return fail(fmt.Errorf("%s names ether1 or is built in: left alone", path))
		}
		t := &probeTarget{path: path, values: rows[0], setup: added}
		t.json = p.jsonItem(ctx, t)
		return t, nil
	}
	for _, it := range rows {
		if safeToChange(it) && !strings.HasPrefix(it["name"], "t012-extra") {
			t := &probeTarget{path: path, id: it[".id"], values: it, setup: added}
			t.json = p.jsonItem(ctx, t)
			return t, nil
		}
	}
	// No item to change: add one, disabled where the menu has disabled.
	args := map[string]string{}
	setup := probeSetup[path]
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
	if _, ok := dump.get(path, "name"); ok && args["name"] == "" {
		args["name"] = "t012-probe"
	}
	for range 12 {
		id, err := p.add(ctx, path, args)
		if err == nil {
			t := &probeTarget{path: path, id: id, created: true, setup: added}
			if t.values, err = p.item(ctx, t); err != nil {
				p.cleanup(ctx, t)
				return nil, err
			}
			t.json = p.jsonItem(ctx, t)
			return t, nil
		}
		need, _ := missingArgs(err, path, dump, args)
		if len(need) == 0 {
			return fail(err)
		}
		for _, arg := range need {
			a, ok := dump.get(path, arg)
			if !ok {
				return fail(err)
			}
			s := p.sampleValues(path, arg, a)
			if len(s) == 0 {
				return fail(fmt.Errorf("%w (no sample value for %s)", err, arg))
			}
			args[arg] = s[0]
		}
	}
	return fail(fmt.Errorf("%s: could not add an item", path))
}

// safeToChange is false for dynamic, default and built-in items and for
// anything on ether1, which carries the test router's management traffic,
// alone or in a list (ether1,ether2), or on the CPU port of a switch chip
// (switch1-cpu), through which ether1 reaches the router on a real one.
func safeToChange(it map[string]string) bool {
	for k, v := range it {
		if (k == "dynamic" || k == "default" || k == "builtin") && v == "true" {
			return false
		}
		for _, part := range strings.Split(v, ",") {
			if part == "ether1" || reSwitchCPU.MatchString(part) {
				return false
			}
		}
	}
	return true
}

var reSwitchCPU = regexp.MustCompile(`^switch\d*-cpu$`)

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

// get reads an argument of the target in RouterOS scripting, which also
// has the values print does not show.
func (p *prober) get(ctx context.Context, t *probeTarget, arg string) (string, error) {
	cmd := fmt.Sprintf(":put [%s get %s]", t.path, arg)
	if t.id != "" {
		cmd = fmt.Sprintf(":put [%s get %s %s]", t.path, t.id, arg)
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

// probeArg finds out whether arg takes a list (the verdict obsUnknown, with
// the reason, when the probe could not tell: no sample value the router
// takes, only one sample, or a write RouterOS answered with success but did
// not make), and what else the writes show: the values read back, the JSON
// type in print .json (7.26+), and of a list the order and duplicates
// RouterOS keeps. Every write is read back: RouterOS may take a value and
// change nothing (connect-to of an L2TP Ethernet interface).
//
// RouterOS scripting reads a list as an array even when it holds one value
// (interface of a PPPoE client): a list. Otherwise each sample is first
// written alone, so that a refusal of "v1,v2" is the comma's and not a bad
// v2 (an address in use, a name that exists). Refused, or taken but not
// kept: one value. Kept: a list RouterOS keeps as text (dns-server of a
// DHCP network) or one value that may hold commas (endpoint-address of a
// WireGuard peer, which reads 192.0.2.1,192.0.2.2 as an array): both.
func (p *prober) probeArg(ctx context.Context, t *probeTarget, arg string, samples []string) argBehavior {
	if _, shown := t.values[arg]; !shown {
		// print does not show it (frame-types of a bridge without
		// vlan-filtering), but it may have a value to put back.
		if v, err := p.get(ctx, t, arg); err == nil && v != "" && v != "nil" {
			t.values = maps.Clone(t.values)
			t.values[arg] = strings.ReplaceAll(v, ";", ",") // an array: a;b
		}
	}
	defer p.restore(context.WithoutCancel(ctx), t, arg)
	var b argBehavior
	var read []string // read back after each sample alone
	prev, prevShown := t.values[arg]
	// write sets v and reads it back. RouterOS does not show some arguments
	// until another one is set (frame-types of a bridge without
	// vlan-filtering): hidden. One it reads back as before took the value
	// and ignored it.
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
			if prevShown && got == prev {
				b.Ignored = true
				return got, false, fmt.Sprintf("%s written, %q read back (as before)", v, got)
			}
			return got, false, fmt.Sprintf("%s written, %q read back", v, got)
		}
		if !shown {
			b.Hidden = true
		}
		prev, prevShown = got, shown
		return got, !shown, ""
	}
	finish := func(obs listObservation, why string) argBehavior {
		b.Obs, b.Why = obs, why
		if obs != obsUnknown {
			b.Why = ""
		}
		if len(read) > 0 {
			b.Values = samples[:len(read)]
			if !b.Hidden && !slices.Equal(read, b.Values) {
				b.Read = read
			}
		}
		if v, ok := t.json[arg]; ok && b.JSON == "" {
			b.JSON = jsonType(v) // as the item was before the probe
		}
		return b
	}
	got, hidden, why := write(samples[0])
	if why != "" {
		return finish(obsUnknown, why)
	}
	read = append(read, got)
	b.JSON = p.jsonValue(ctx, t, arg)
	list := false
	if !hidden {
		if ty, err := p.typeOf(ctx, t, arg); err != nil {
			return finish(obsUnknown, ":typeof: "+err.Error())
		} else if ty == "array" {
			list = true
		}
	}
	if len(samples) < 2 {
		if list {
			return finish(obsList, "")
		}
		return p.oneSample(ctx, t, arg, samples[0], got, hidden, finish)
	}
	got, hidden2, why := write(samples[1])
	if list {
		// The verdict stands; the second value, if taken, gives the order.
		if why == "" && !hidden2 {
			read = append(read, got)
			b.Order, b.Dup, b.DupErr = p.order(ctx, t, arg, samples, read)
		}
		return finish(obsList, "")
	}
	if why != "" {
		return finish(obsUnknown, why)
	}
	read = append(read, got)
	if err := p.set(ctx, t, arg, samples[0]+","+samples[1]); err != nil {
		return finish(obsSingle, "") // each value taken alone: the comma is refused
	}
	if hidden || hidden2 {
		return finish(obsUnknown, "taken, but not shown when read back")
	}
	two, err := p.value(ctx, t, arg)
	switch {
	case err != nil:
		return finish(obsUnknown, err.Error())
	case holds(two, samples[0]) && holds(two, samples[1]):
		b.Order, b.Dup, b.DupErr = p.order(ctx, t, arg, samples, read)
		return finish(obsBoth, "")
	case two == got || two == samples[0] || two == samples[1]:
		// Taken but not made, or made as one of the values: one value.
		return finish(obsSingle, "")
	}
	return finish(obsUnknown, fmt.Sprintf("%s,%s written, %q read back", samples[0], samples[1], two))
}

// oneSample decides on an argument with one sample value v, which scripting
// does not read as an array (so not a list RouterOS keeps as one), by
// writing "v,v". Refused: one value, as the lists RouterOS keeps as text
// take a duplicate (they keep or drop it). Kept twice: such a list (both).
// Read back as v alone: a list that drops the duplicate, or one value that
// takes the comma and keeps one: no verdict.
func (p *prober) oneSample(ctx context.Context, t *probeTarget, arg, v, got string, hidden bool,
	finish func(listObservation, string) argBehavior) argBehavior {
	if hidden {
		return finish(obsUnknown, "one sample value only, not shown when read back")
	}
	if err := p.set(ctx, t, arg, v+","+v); err != nil {
		if reDuplicate.MatchString(err.Error()) {
			// A list that refuses duplicates (ranges of a pool) says so.
			return finish(obsUnknown, fmt.Sprintf("one sample value only; %s,%s refused as a duplicate: %s",
				v, v, routerMessage(err)))
		}
		return finish(obsSingle, "")
	}
	two, err := p.value(ctx, t, arg)
	switch {
	case err != nil:
		return finish(obsUnknown, err.Error())
	case strings.Count(strings.ToLower(two), strings.ToLower(got)) >= 2:
		b := finish(obsBoth, "")
		b.Dup = "kept"
		return b
	}
	return finish(obsUnknown, fmt.Sprintf("one sample value only; %s,%s written, %q read back", v, v, two))
}

// order writes "b,a" and "a,a" to a list and says what RouterOS keeps of
// them: the order (kept, sorted, ignored, other, refused) and the duplicate
// (kept, dropped, refused, other). read is what RouterOS read back of a and
// b alone, as it may write a value in another form (192.0.2.1/32). Each pair
// is written after one value alone, as RouterOS may ignore a write of the
// same values in another order. An order that looks kept is written the
// other way round too: RouterOS may sort in an order of its own that
// happens to be b,a; and then b,a once more over a,b, which RouterOS may
// ignore (ignored: kept as written, but a reorder does nothing).
func (p *prober) order(ctx context.Context, t *probeTarget, arg string, s, read []string) (order, dup, dupErr string) {
	var lastErr error
	try := func(v string) (string, bool) {
		if lastErr = p.set(ctx, t, arg, v); lastErr != nil {
			return "", false
		}
		got, err := p.value(ctx, t, arg)
		return got, err == nil
	}
	ab, ba, aa := read[0]+","+read[1], read[1]+","+read[0], read[0]+","+read[0]
	// b alone first: an item that holds a,b already (the path of both)
	// would read a "b,a" RouterOS ignored as sorted.
	try(s[1])
	got, ok := try(s[1] + "," + s[0])
	switch {
	case !ok:
		order = "refused"
	case strings.EqualFold(got, ba):
		order = "kept"
		try(s[0]) // as above: an ignored "a,b" must not read as sorted
		if again, ok := try(s[0] + "," + s[1]); ok && strings.EqualFold(again, ba) {
			order = "sorted"
		} else if !ok || !strings.EqualFold(again, ab) {
			order = "other"
		} else if back, ok := try(s[1] + "," + s[0]); ok && strings.EqualFold(back, ab) {
			// Holding a,b, it takes b,a and keeps a,b: a write that only
			// reorders the values changes nothing (servers of the NTP
			// client).
			order = "ignored"
		}
	case strings.EqualFold(got, ab):
		order = "sorted"
	default:
		order = "other"
	}
	got, ok = try(s[0] + "," + s[0])
	switch {
	case !ok && lastErr != nil:
		dup, dupErr = "refused", routerMessage(lastErr)
	case !ok:
		dup = "refused"
	case strings.EqualFold(got, aa):
		dup = "kept"
	case strings.EqualFold(got, read[0]):
		dup = "dropped"
	default:
		dup = "other"
	}
	return order, dup, dupErr
}

// routerMessage is RouterOS's answer in an error of the API, without the
// prefix of the client library.
func routerMessage(err error) string {
	msg := strings.TrimPrefix(err.Error(), "from RouterOS device: ")
	return strings.Join(strings.Fields(msg), " ")
}

// jsonItem reads the target in print .json (RouterOS 7.26+), nil where the
// router has no .json or the reply cannot be read.
func (p *prober) jsonItem(ctx context.Context, t *probeTarget) map[string]any {
	if !p.json {
		return nil
	}
	q := []string{t.path + "/print", "=.json="}
	if t.id != "" {
		q = append(q, "?.id="+t.id)
	}
	rows, _, err := p.r.run(ctx, q...)
	if err != nil || len(rows) != 1 {
		return nil
	}
	items, err := parseJSONItems(rows[0][".json"])
	if err != nil || len(items) != 1 {
		return nil
	}
	return items[0]
}

// jsonValue is the JSON type of an argument of the target as it is now, ""
// where it is not shown or the router has no .json.
func (p *prober) jsonValue(ctx context.Context, t *probeTarget, arg string) string {
	if v, ok := p.jsonItem(ctx, t)[arg]; ok {
		return jsonType(v)
	}
	return ""
}

// freshSkip lists menus whose new items the probe does not add: a container
// would fetch its image from the network.
var freshSkip = map[string]bool{"/container": true}

// fresh adds an item to a menu as a user would, with no argument but those
// add refuses to go without (and disabled where the menu has it), to learn
// which arguments add requires and which values RouterOS gives an item
// nobody set. A second item, with the second sample of each required
// argument, tells a value RouterOS picks (bridge1, bridge2; a MAC address)
// from a default. Both are removed again. ok is false for a menu without
// items (/ip/dns), which has nothing to add.
func (p *prober) fresh(ctx context.Context, path string, dump syntaxDump) (m menuFresh, ok bool) {
	rows, _, err := p.r.run(ctx, path+"/print")
	if err != nil {
		return menuFresh{Why: "print: " + err.Error()}, true
	}
	if len(rows) == 1 && rows[0][".id"] == "" {
		return menuFresh{}, false
	}
	setup := probeSetup[path]
	var added []string // items removed afterwards, setup items first
	defer func() {
		cleanCtx := context.WithoutCancel(ctx)
		for i := len(added) - 1; i >= 0; i-- {
			path, id, _ := strings.Cut(added[i], " ")
			p.cleanup(cleanCtx, &probeTarget{path: path, id: id, created: true})
		}
	}()
	for _, it := range setup.items {
		id, err := p.add(ctx, it.path, it.args)
		if err != nil {
			return menuFresh{Why: fmt.Sprintf("setup %s: %v", it.path, err)}, true
		}
		added = append(added, it.path+" "+id)
	}
	args := map[string]string{}
	if _, ok := dump.get(path, "disabled"); ok {
		args["disabled"] = "yes"
	}
	fromSetup := map[string]bool{}
	setupGiven := false
	var first string
	for range 12 {
		id, err := p.add(ctx, path, args)
		if err == nil {
			first = id
			break
		}
		names, sure := missingArgs(err, path, dump, args)
		if len(names) == 0 && !setupGiven && len(setup.args) > 0 {
			// The error names nothing: give what the menu is known to need.
			setupGiven = true
			for k, v := range setup.args {
				if args[k] == "" {
					args[k], fromSetup[k] = v, true
					m.Filled = append(m.Filled, k)
				}
			}
			continue
		}
		if len(names) == 0 {
			return menuFresh{Why: err.Error()}, true
		}
		for _, n := range names {
			v := setup.args[n]
			if v != "" {
				fromSetup[n] = true
			} else {
				a, ok := dump.get(path, n)
				s := p.sampleValues(path, n, a)
				if !ok || len(s) == 0 {
					return menuFresh{Why: fmt.Sprintf("%v (no sample value for %s)", err, n)}, true
				}
				v = s[0]
			}
			args[n] = v
			if sure {
				m.Required = append(m.Required, n)
			} else {
				m.Filled = append(m.Filled, n)
			}
		}
	}
	if first == "" {
		return menuFresh{Why: "could not add an item"}, true
	}
	added = append(added, path+" "+first)
	t1 := &probeTarget{path: path, id: first}
	it1, err := p.item(ctx, t1)
	if err != nil {
		return menuFresh{Why: err.Error()}, true
	}
	j1 := p.jsonItem(ctx, t1)
	args2 := maps.Clone(args)
	for k := range args {
		if a, ok := dump.get(path, k); ok && k != "disabled" && !fromSetup[k] {
			if s := p.sampleValues(path, k, a); len(s) >= 2 {
				args2[k] = s[1]
			}
		}
	}
	var it2 map[string]string
	if id, err := p.add(ctx, path, args2); err == nil {
		added = append(added, path+" "+id)
		if it2, err = p.item(ctx, &probeTarget{path: path, id: id}); err == nil {
			m.Compared = true
		}
	}
	m.Added, m.Values = true, map[string]freshValue{}
	slices.Sort(m.Required)
	slices.Sort(m.Filled)
	for _, arg := range dump.args(path) {
		if _, set := args[arg]; set {
			continue
		}
		v, shown := it1[arg]
		jv, inJSON := j1[arg]
		if (!shown || v == "") && !inJSON {
			continue
		}
		fv := freshValue{Value: v}
		if inJSON {
			fv.JSON = jsonType(jv)
		}
		fv.Picked = m.Compared && it2[arg] != v
		m.Values[arg] = fv
	}
	return m, true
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

// sampleValues returns the values of samples.txt for an argument, or else
// those its syntax gives.
func (p *prober) sampleValues(path, arg string, a argSyntax) []string {
	if line, ok := samplesFor(p.samples, path, arg); ok {
		return line.values
	}
	return sampleValues(arg, a)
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
		if !strings.HasPrefix(path, "/") || path == "/path" || probeSkipPaths[path] || hardwareSkip(path, "") {
			continue
		}
		for tf, mt := range providerArgs(res.Schema, routeros.AttributeDrift(numeric, path)) {
			a, ok := dump.get(path, mt)
			if !ok || seen[path+" "+mt] || hardwareSkip(path, mt) {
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
	// In the same order on every run: one argument can make RouterOS refuse
	// another (tagged and untagged of a bridge VLAN).
	for _, c := range out {
		slices.SortFunc(c, func(a, b probeCandidate) int { return strings.Compare(a.arg, b.arg) })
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

// freshPaths lists the provider's menus the probe adds new items to, to see
// what add requires and what a new item gets.
func freshPaths(dump syntaxDump) map[string]bool {
	out := map[string]bool{}
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		if !strings.HasPrefix(path, "/") || path == "/path" || probeSkipPaths[path] || freshSkip[path] ||
			hardwareSkip(path, "") {
			continue
		}
		if len(dump.args(path)) > 0 {
			out[path] = true
		}
	}
	return out
}

// listProbeCmd probes the test router of make testenv-env (API on
// 127.0.0.1, a CHR) and writes what it saw to listsDir/<version>.txt and
// addedDir/<version>.txt. With a filter only those paths are probed and
// the rest of the files is kept; without, the files are written anew.
func listProbeCmd(filter string) error {
	address := "127.0.0.1:" + os.Getenv("ROS_TEST_API_PORT")
	if *hardware != "" {
		var err error
		if address, err = hardwareAddress(*hardware); err != nil {
			return err
		}
	} else if os.Getenv("ROS_TEST_API_PORT") == "" {
		return fmt.Errorf(`no test router: eval "$(make -s testenv-env NAME=...)" first`)
	}
	user := os.Getenv("ROS_USERNAME")
	if user == "" {
		user = "admin"
	}
	// Ctrl-C stops the probe after the argument it is on, which it puts back
	// first; a second Ctrl-C quits at once and leaves the router as it is.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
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
	c, err := dialAPI(ctx, address, user, os.Getenv("ROS_PASSWORD"))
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
	chr := rows[0]["board-name"] == "CHR" || strings.HasPrefix(rows[0]["board-name"], "CHR ") // CHR QEMU Standard PC (...)
	switch {
	case *hardware != "" && chr:
		return errors.New("-hardware names a real router, this is a CHR: probe it without -hardware")
	case *hardware == "" && !chr:
		// A tunnel to a real router is on 127.0.0.1 too.
		return fmt.Errorf("the router is a %s, not a CHR: the probe changes the router, it runs only on a test "+
			"router (a real one with -hardware)", rows[0]["board-name"])
	}
	if err := isTestenv(ctx, p.r); err != nil {
		return err
	}
	version, _, _ := strings.Cut(rows[0]["version"], " ")
	if rows[0]["architecture-name"] == "arm64" {
		version += "-arm64"
	}
	if *hardware != "" {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		if err := bareRouter(ctx, p.r, host); err != nil {
			return err
		}
		version = hardwareVersion(version, *hardware)
		log.Printf("probing the real router %s (%s) as %s", rows[0]["board-name"], host, version)
	}
	// print .json (RouterOS 7.26+) shows a list as an array, read without
	// writing anything; 7.24 and 7.25 answer "unknown parameter".
	_, _, jsonErr := p.r.run(ctx, "/system/resource/print", "=.json=")
	p.json = jsonErr == nil
	dumps, err := loadSyntaxDumps(syntaxDir)
	if err != nil {
		return err
	}
	dump, ok := dumps[version]
	if !ok {
		return fmt.Errorf("no syntax dump of RouterOS %s: run -syntax-dump first", version)
	}
	file := filepath.Join(listsDir, version+".txt")
	addedFile := filepath.Join(addedDir, version+".txt")
	seen, menus, err := probeKept(file, addedFile, filter)
	if err != nil {
		return err
	}
	if p.samples, err = loadSamples(samplesFile); err != nil {
		return err
	}
	cands := probeCandidates(dump, version)
	fresh := freshPaths(dump)
	var paths []string
	for path := range cands {
		if filter == "" || strings.HasPrefix(path, filter) {
			paths = append(paths, path)
		}
	}
	for path := range fresh {
		if _, ok := cands[path]; !ok && (filter == "" || strings.HasPrefix(path, filter)) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	var unprobed []string
	for _, path := range paths {
		if ctx.Err() != nil || router.lost != nil {
			break
		}
		if fresh[path] {
			if m, ok := p.fresh(ctx, path, dump); ok {
				menus[path] = m
				if !m.Added {
					unprobed = append(unprobed, fmt.Sprintf("%s: no new item (%s)", path, m.Why))
				}
			}
		}
		if len(cands[path]) == 0 || ctx.Err() != nil {
			continue
		}
		t, err := p.target(ctx, path, dump)
		if err != nil {
			unprobed = append(unprobed, fmt.Sprintf("%s: no item to probe (%v)", path, err))
			for _, cand := range cands[path] {
				seen[path+" "+cand.arg] = argBehavior{Obs: obsUnknown, Why: fmt.Sprintf("no item to probe (%v)", err)}
			}
			continue
		}
		for _, cand := range cands[path] {
			if ctx.Err() != nil {
				break
			}
			a, _ := dump.get(path, cand.arg)
			samples := p.sampleValues(path, cand.arg, a)
			line, _ := samplesFor(p.samples, path, cand.arg)
			b := argBehavior{Obs: obsUnknown, Why: "no sample value"}
			if v, ok := t.json[cand.arg]; ok {
				b.JSON = jsonType(v)
			}
			if len(samples) > 0 {
				b = p.probeWith(ctx, t, cand.arg, samples, line.with)
			}
			if b.Obs == obsUnknown {
				unprobed = append(unprobed, fmt.Sprintf("%s %s: no verdict (%s)", path, cand.arg, b.Why))
			}
			if b.jsonDisagrees() {
				log.Printf("%s %s: the probe says %s, print .json %s", path, cand.arg, b.Obs, b.JSON)
			}
			seen[path+" "+cand.arg] = b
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
	for _, dir := range []string{listsDir, addedDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := writeLists(file, version, seen); err != nil {
		return err
	}
	if err := writeAdded(addedFile, version, menus); err != nil {
		return err
	}
	log.Printf("wrote %s and %s; no verdict:", file, addedFile)
	for _, u := range unprobed {
		log.Printf("  %s", u)
	}
	if len(p.failedRestores) > 0 {
		return errors.New(restoreReport(p.failedRestores))
	}
	log.Print(restoreReport(nil))
	return nil
}

// testenvMarker is the certificate template make testenv-up adds to every
// test router (tools/testenv, provision.go). The probe changes the router
// and adds and removes items in every menu, so a CHR on 127.0.0.1 is not
// enough: a tunnel to another CHR is there too.
const testenvMarker = "routeros-testenv"

// isTestenv fails unless the router has the marker of make testenv-up.
func isTestenv(ctx context.Context, r probeRouter) error {
	rows, _, err := r.run(ctx, "/certificate/print", "?name="+testenvMarker)
	if err != nil || len(rows) != 1 {
		return fmt.Errorf("no certificate %s on the router (%v): the probe changes the router, it runs only on "+
			"a router of make testenv-up, or a real test router that has it added by hand (-hardware)", testenvMarker, err)
	}
	return nil
}

// probeKept is what -list-probe keeps of the files it rewrites: with a
// filter the lines of the other paths, without one nothing. A file that
// cannot be read stops the probe, which would otherwise drop the other paths.
func probeKept(listsFile, addedFile, filter string) (map[string]argBehavior, map[string]menuFresh, error) {
	seen, menus := map[string]argBehavior{}, map[string]menuFresh{}
	if filter == "" {
		return seen, menus, nil
	}
	old, err := loadArgBehaviors(listsFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("%w: fix the file, or probe every path (no -f)", err)
	}
	for k, v := range old {
		if !strings.HasPrefix(k, filter) {
			seen[k] = v
		}
	}
	oldMenus, err := loadAdded(addedFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("%w: fix the file, or probe every path (no -f)", err)
	}
	for k, v := range oldMenus {
		if !strings.HasPrefix(k, filter) {
			menus[k] = v
		}
	}
	return seen, menus, nil
}

// restoreReport says what the probe could not put back on the router.
func restoreReport(failed []string) string {
	if len(failed) == 0 {
		return "everything the probe changed was put back"
	}
	return fmt.Sprintf("%d change(s) of the probe not put back, the router differs from before:\n  %s",
		len(failed), strings.Join(failed, "\n  "))
}

func writeLists(file, version string, seen map[string]argBehavior) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Arguments of RouterOS %s that take a list (list) or one value (single), as the\n", version)
	b.WriteString("# list probe saw them on a test router (go run ./tools/schema_changes -list-probe);\n")
	b.WriteString("# both: each value taken, the two kept (a list kept as text, or a value that may\n")
	b.WriteString("# hold commas); unknown: the probe could not tell, and why. Fields: json= the type in\n")
	b.WriteString("# print .json (7.26+); order= of b,a written (kept, sorted, ignored: a write that\n")
	b.WriteString("# only reorders is ignored, other, refused); dup= of a,a (kept, dropped, refused,\n")
	b.WriteString("# other), duperr= the refusal of a,a; values= written, read= read back where it\n")
	b.WriteString("# differs; hidden: not shown when read back; ignored: read back as before.\n")
	for _, k := range slices.Sorted(maps.Keys(seen)) {
		b.WriteString(redactMAC(seen[k].line(k)) + "\n")
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// loadArgBehaviors reads a file of the list probe.
func loadArgBehaviors(file string) (map[string]argBehavior, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]argBehavior{}
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, b, err := parseBehavior(line)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %v: %q", file, n, err, line)
		}
		out[k] = b
	}
	return out, sc.Err()
}
