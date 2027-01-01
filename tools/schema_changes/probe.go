package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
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
	"syscall"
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
// running, and users. With -access it probes those of accessPaths on a CHR.
// Of the RouterBOARD settings it probes only those of onlyArgs, and checks
// them at the end (bootSettings, guards.go).
var probeSkipPaths = map[string]bool{
	"/ip/service": true, "/user": true, "/user/group": true, "/user/settings": true, "/ip/ssh": true,
	"/certificate": true, "/system/reboot": true, "/system/watchdog": true,
}

var accessProbe = flag.Bool("access", false, "With -list-probe on a CHR: also probe the menus of access to "+
	"the router (/ip/service on www-ssl, users, groups and certificates of the probe's own, /ip/ssh, the "+
	"clock); the probe itself goes over the plain API")

var probeMenus = flag.String("menu", "", "With -list-probe: probe only these menus (/ip/dhcp-server/alert,/ip/socks), "+
	"also ones the provider does not have, with every argument and what clears it; existing: every menu of the "+
	"provider with an argument whose removal the plan does not show")

// accessPaths are probed only with -access, and accessArgs of other menus:
// changed on items of the probe's own (ownItemPaths, targetNames), never on
// what the probe connects with or as.
var (
	accessPaths = map[string]bool{"/ip/service": true, "/user": true, "/user/group": true, "/ip/ssh": true,
		"/certificate": true, "/user/ssh-keys": true}
	accessArgs = map[string]bool{"/system/clock date": true, "/system/clock time": true}
	// ownItemPaths: the probe always adds the item it changes, never one
	// of the router's (a file of testenv or of a package).
	ownItemPaths = map[string]bool{"/user": true, "/user/group": true, "/certificate": true, "/user/ssh-keys": true,
		"/file": true,
		// The others are the apps of the catalog, which nobody can add again.
		"/app": true,
		// A router may show an entry default, a QKD provider without an
		// address: it takes no change, and a reboot removes it.
		"/system/keymat-provider": true}
	// targetNames: the item the probe changes is this one, or none.
	targetNames = map[string]string{"/ip/service": "www-ssl"}
)

// skipPath tells whether the probe leaves a path alone, and skipArg an
// argument of a path it probes.
func skipPath(path string) bool {
	if accessPaths[path] {
		return !*accessProbe
	}
	return probeSkipPaths[path]
}

// whyLeftAlone tells why the probe does not touch a menu, or "" where it does.
func whyLeftAlone(path string) string {
	switch {
	case skipPath(path) && accessPaths[path]:
		return "the probe changes this menu of access to the router only with -access, on a CHR"
	case skipPath(path):
		return "the probe leaves this menu alone, as it keeps the router reachable and running"
	case hardwareSkip(path, ""):
		return "the probe leaves the power of the ports of a real router alone"
	}
	return ""
}

// askedMenus are those of -menu that can be probed on a release, and why the others
// cannot. A menu that no release has is a typo.
func askedMenus(asked []string, dumps map[string]syntaxDump, version string) (menus []string, skipped map[string]string, err error) {
	skipped = map[string]string{}
	for _, path := range asked {
		known := false
		for _, dump := range dumps {
			known = known || len(dump.args(path)) > 0
		}
		why := whyLeftAlone(path)
		switch {
		case !known:
			return nil, nil, fmt.Errorf("-menu: no syntax dump has a menu %s", path)
		case len(dumps[version].args(path)) == 0:
			skipped[path] = fmt.Sprintf("the syntax dump of RouterOS %s has no such menu", version)
		case why != "":
			skipped[path] = why
		default:
			menus = append(menus, path)
		}
	}
	return menus, skipped, nil
}

func skipArg(path, arg string) bool {
	return accessArgs[path+" "+arg] && !*accessProbe
}

// hardwareSkip is what the probe leaves alone on a real router (-hardware):
// power out of a port (PoE, power-cycle) could feed or cut a device on its
// cable. A CHR has none of it. power-cycle-ping-address it probes with
// -poe-port, on that port, with power-cycle-ping-enabled=no (poeTarget).
func hardwareSkip(path, arg string) bool {
	if *hardware == "" {
		return false
	}
	if path == "/interface/ethernet" && arg == "power-cycle-ping-address" && *poePort != "" {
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
	if errors.Is(err, errNoAnswer) || lostConnection(err) {
		a.lost = fmt.Errorf("%s: %w", sentence[0], err)
		a.c.Close()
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

// lostConnection tells a lost connection from a refusal: only a !trap of
// RouterOS refuses a command. Anything else (EOF, a reset, a !fatal that
// ends the session) leaves what the command did unknown, so no verdict may
// rest on it and the probe writes nothing. What the guard of the probe refuses was
// not sent, and the connection is there.
func lostConnection(err error) bool {
	if err == nil || ofGuard(err) {
		return false
	}
	var dev *api.DeviceError
	return !errors.As(err, &dev) || dev.Sentence == nil || dev.Sentence.Word != "!trap"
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
	notCompared    []string     // "path id argument" that neither print nor get shows (asBefore)
	json           bool         // print takes .json (RouterOS 7.26+)
	samples        []sampleLine // samples.txt
	// leaveAlone: "path argument" a guard keeps the probe from writing, and
	// why (a RouterBOARD setting the first read did not show).
	leaveAlone map[string]string
	setups     map[string]ownSetup // what the own part of a menu says it needs
	items      map[string]ownItems // and which items of the router it allows
	undo       map[string]bool     // "path argument" that has no value again after an unset or an empty one (undoes)
	menus      map[string]menuInfo // the commands of each menu, nil when nobody has dumped them
	dump       syntaxDump
	reads      map[string]readAnswers // "path argument": what the menu at hand showed (reads.go)
	settled    time.Time              // until then what the probe added last can be unknown to other menus (whenKnown)
}

// probeTarget is the item of a menu the probe changes.
type probeTarget struct {
	path, id string            // id "" for a menu without items (/ip/dns)
	values   map[string]string // the item before the probe
	created  bool
	addArgs  map[string]string // the arguments it was added with, when created
	setup    []string          // items added for it (path id), removed after it
	json     map[string]any    // the item in print .json (7.26+), before the probe
	renamed  bool              // it got another id when the probe changed it (renameArgs)
	notRead  map[string]bool   // arguments that neither print nor get shows (asBefore)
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
// needed here, not proven required. The guard of the probe asks for none.
func missingArgs(err error, path string, dump syntaxDump, args map[string]string) (names []string, sure bool) {
	if ofGuard(err) {
		return nil, false
	}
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
	"/routing/ospf/interface":          {[]probeItem{ospfInstance, ospfArea}, map[string]string{"area": "t012-probe"}},
	"/routing/ospf/interface-template": {[]probeItem{ospfInstance, ospfArea}, map[string]string{"area": "t012-probe"}},
	// Not an interface that has a DHCP client, as the alert sends requests of its own.
	"/ip/dhcp-server/alert": {[]probeItem{{"/interface/bridge", map[string]string{"name": "lifecycle-a"}},
		{"/interface/bridge", map[string]string{"name": "lifecycle-b"}}}, nil},
	"/ip/arp":                {nil, map[string]string{"address": "192.0.2.1", "interface": "ether2"}},
	"/ip/ipsec/identity":     {[]probeItem{ipsecPeer}, map[string]string{"peer": "t012-probe"}},
	"/ip/ipsec/policy":       {[]probeItem{ipsecPeer}, map[string]string{"peer": "t012-probe", "tunnel": "yes"}},
	"/interface/bridge/port": {nil, map[string]string{"bridge": "bridge", "interface": "ether4"}},
	"/interface/bridge/vlan": {nil, map[string]string{"bridge": "bridge", "vlan-ids": "100"}},
	"/interface/bridge/host": {nil, map[string]string{"bridge": "bridge", "interface": "ether4",
		"mac-address": "02:00:00:00:01:03"}},
	// MST instances need a bridge with MSTP and VLAN filtering, and an entry
	// of a port the port in it.
	"/interface/bridge/msti": {[]probeItem{mstpBridge}, map[string]string{"bridge": "t012-probe-mst",
		"identifier": "1", "vlan-mapping": "10"}},
	"/interface/bridge/port/mst-override": {[]probeItem{mstpBridge, mstpInstance,
		{"/interface/bridge/port", map[string]string{"bridge": "t012-probe-mst", "interface": "ether3"}},
		{"/interface/bridge/port", map[string]string{"bridge": "t012-probe-mst", "interface": "ether4"}}},
		map[string]string{"interface": "ether4", "identifier": "1"}},
	"/interface/ipipv6":     {nil, map[string]string{"remote-address": "2001:db8::1"}},
	"/interface/l2tp-ether": {nil, map[string]string{"connect-to": "192.0.2.1", "circuit-id": "t012"}},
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
	// A container needs a veth and an image: one of the probe's own
	// (probeImage, an extra item), imported with file=, never a remote
	// image, which a router with internet would pull for each item.
	// Mounts need device-mode container (make testenv-up
	// DEVICE_MODE=container).
	"/container": {[]probeItem{containerVeth}, map[string]string{"interface": "t012-probe-ct",
		"root-dir": "t012-probe-ct", "file": "t012a.tar"}},
	"/file":             {nil, map[string]string{"name": "t012-probe.txt", "contents": "t012\n"}},
	"/container/mounts": {nil, map[string]string{"list": "t012-probe", "dst": "/data"}},
	"/tool/netwatch":    {nil, map[string]string{"host": "192.0.2.1", "type": "https"}},
	"/tool/romon/port":  {nil, map[string]string{"interface": "ether2"}},
	"/system/keymat-provider": {nil, map[string]string{"type": "hkdf", // 32 bytes or more
		"hkdf-secret": "00112233445566778899AABBCCDDEEFF00112233445566778899AABBCCDDEEFF"}},
	"/interface/bonding":     {nil, map[string]string{"slaves": "ether3,ether4"}},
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
	// Items of the probe's own in the menus of access (-access): a user in
	// the read group with a password of its own, a group, a certificate, an
	// SSH key of a user of its own.
	"/user":          {nil, map[string]string{"group": "read", "password": "t012-Probe-only-9x"}},
	"/user/group":    {nil, map[string]string{"policy": "read"}},
	"/certificate":   {nil, map[string]string{"common-name": "t012-probe", "key-size": "prime256v1"}},
	"/user/ssh-keys": {[]probeItem{probeUser}, map[string]string{"user": "t012-probe-user", "key": probeSSHKey}},
	// ZeroTier (ARM only) has the instance zt1 once its package is there. The
	// network ID belongs to no network, like the documentation addresses:
	// never a public one a router with internet would join.
	"/zerotier/controller": {nil, map[string]string{"instance": "zt1"}},
	"/zerotier/interface":  {nil, map[string]string{"instance": "zt1", "network": "0000000000000001"}},
}

// probeExtras lists items the probe adds before it probes a menu, whether
// the menu has an item to change or not, and removes after: the second value
// of a reference (a second pool for next-pool), so that one sample is not
// all the probe can write. They are named t012-extra*, never the target.
var probeExtras = map[string][]probeItem{
	"/ip/pool": extraPools,
	"/interface/bridge/msti": {
		{"/interface/bridge", map[string]string{"name": "t012-extra1", "protocol-mode": "mstp", "vlan-filtering": "yes"}},
		{"/interface/bridge", map[string]string{"name": "t012-extra2", "protocol-mode": "mstp", "vlan-filtering": "yes"}},
	},
	"/ip/hotspot":              extraPools,
	"/ip/hotspot/user/profile": extraPools,
	"/ip/ipsec/mode-config":    extraPools,
	"/ip/firewall/mangle":      extraTables,
	"/ipv6/firewall/mangle":    extraTables,
	"/interface/wireguard":     extraVRFs,
	"/ip/ipsec/identity": append([]probeItem{
		{"/ip/ipsec/policy/group", map[string]string{"name": "t012-extra1"}},
		{"/ip/ipsec/policy/group", map[string]string{"name": "t012-extra2"}},
	}, extraCerts...),
	"/ip/service":            append(slices.Clone(extraVRFs), extraCerts...),
	"/ip/reverse-proxy":      append(slices.Clone(extraVRFs), extraCerts...),
	"/system/logging/action": extraVRFs,
	"/ip/tftp/settings":      extraVRFs, // Next to vrf there is one setting only.
	"/interface/list/member": {
		{"/interface/list", map[string]string{"name": "t012-extra1"}},
		{"/interface/list", map[string]string{"name": "t012-extra2"}},
	},
	"/interface/vxlan/vteps": {
		{"/interface/vxlan", map[string]string{"name": "t012-extra1", "vni": "102"}},
		{"/interface/vxlan", map[string]string{"name": "t012-extra2", "vni": "103"}},
	},
	"/ip/dns/adlist": {
		{"/file", map[string]string{"name": "t012-extra1.txt", "contents": "0.0.0.0 example.net\n"}},
		{"/file", map[string]string{"name": "t012-extra2.txt", "contents": "0.0.0.0 example.org\n"}},
	},
	"/user/ssh-keys": {
		{"/user", map[string]string{"name": "t012-extra1", "group": "read", "password": "t012-Probe-only-9x"}},
		{"/user", map[string]string{"name": "t012-extra2", "group": "read", "password": "t012-Probe-only-9x"}},
	},
	"/zerotier/controller": extraZeroTier,
	"/zerotier/interface":  extraZeroTier,
	"/ip/ipsec/policy": {
		{"/ip/ipsec/proposal", map[string]string{"name": "t012-extra1"}},
		{"/ip/ipsec/proposal", map[string]string{"name": "t012-extra2"}},
	},
	"/ip/hotspot/profile": append([]probeItem{
		{"/ip/hotspot/user/profile", map[string]string{"name": "t012-extra1"}},
		{"/ip/hotspot/user/profile", map[string]string{"name": "t012-extra2"}},
	}, extraCerts...),
	// Two images of the probe's own: t012a.tar for the container, and
	// t012b.tar to change file to.
	"/container": {
		{"/file", map[string]string{"name": "t012a.tar", "contents": probeImage("t012a")}},
		{"/file", map[string]string{"name": "t012b.tar", "contents": probeImage("t012b")}},
		{"/interface/veth", map[string]string{"name": "t012-extra1", "address": "192.0.2.21/24", "gateway": "192.0.2.1"}},
		{"/interface/veth", map[string]string{"name": "t012-extra2", "address": "192.0.2.22/24", "gateway": "192.0.2.1"}},
		{"/container/mounts", map[string]string{"list": "t012-extra1", "src": "/t012-extra1", "dst": "/t012a"}},
		{"/container/mounts", map[string]string{"list": "t012-extra2", "src": "/t012-extra2", "dst": "/t012b"}},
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
	extraVRFs = []probeItem{
		{"/interface/bridge", map[string]string{"name": "t012-extra-vrf1"}},
		{"/interface/bridge", map[string]string{"name": "t012-extra-vrf2"}},
		{"/ip/vrf", map[string]string{"name": "t012-extra1", "interfaces": "t012-extra-vrf1"}},
		{"/ip/vrf", map[string]string{"name": "t012-extra2", "interfaces": "t012-extra-vrf2"}},
	}
	// Certificates with their keys (addItem signs them), elliptic: signed
	// in a moment.
	extraCerts = []probeItem{
		{"/certificate", map[string]string{"name": "t012-extra1", "common-name": "t012-extra1", "key-size": "prime256v1"}},
		{"/certificate", map[string]string{"name": "t012-extra2", "common-name": "t012-extra2", "key-size": "prime256v1"}},
	}
	extraZeroTier = []probeItem{{"/zerotier", map[string]string{"name": "t012-extra1", "port": "9994"}}}
	extraTables   = []probeItem{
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
	mstpBridge   = probeItem{"/interface/bridge", map[string]string{"name": "t012-probe-mst",
		"protocol-mode": "mstp", "vlan-filtering": "yes"}}
	mstpInstance = probeItem{"/interface/bridge/msti", map[string]string{"bridge": "t012-probe-mst",
		"identifier": "1", "vlan-mapping": "10"}}
	// IKEv2: an identity of an IKEv1 peer takes no my-id or remote-id but auto.
	ipsecPeer = probeItem{"/ip/ipsec/peer", map[string]string{"name": "t012-probe", "address": "192.0.2.1/32",
		"exchange-mode": "ike2"}}
	containerVeth = probeItem{"/interface/veth", map[string]string{"name": "t012-probe-ct",
		"address": "192.0.2.20/24", "gateway": "192.0.2.1"}}
	vxlanVtep  = probeItem{"/interface/vxlan", map[string]string{"name": "t012-probe-vx", "vni": "101"}}
	adlistFile = probeItem{"/file", map[string]string{"name": "t012-probe-adlist.txt", "contents": "0.0.0.0 example.com\n"}}
	probeUser  = probeItem{"/user", map[string]string{"name": "t012-probe-user", "group": "read",
		"password": "t012-Probe-only-9x"}}
	// A made-up public key, never a key of anyone's.
	probeSSHKey  = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOaGdYo7Kc0fGnLsBo7uVhGqN0wQ7cH3d7pA1yH8rTk0 t012-probe"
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
	_, done, err := p.whenKnown(ctx, func() ([]map[string]string, map[string]string, error) {
		return p.r.run(ctx, sentence(path+"/add", args)...)
	})
	if err != nil {
		return "", err
	}
	return done["ret"], nil
}

// argTargets: an argument probed on an item of its own, added with these
// arguments next to the target (address-pool of a mode config, which
// RouterOS refuses next to an address, which it cannot unset).
var argTargets = map[string]map[string]string{
	"/ip/ipsec/mode-config address-pool": {"name": "t012-probe-arg", "address-pool": "t012-extra2"},
	// Nothing takes these back from an item of the router (noWayBack).
	"/interface/bridge admin-mac":                     {"name": "t012-probe-arg", "disabled": "yes"},
	"/interface/bridge dhcp-snooping-option82-policy": {"name": "t012-probe-arg", "disabled": "yes"},
	"/interface/bridge ether-type":                    {"name": "t012-probe-arg", "disabled": "yes"},
	"/interface/bridge frame-types":                   {"name": "t012-probe-arg", "disabled": "yes"},
	"/interface/bridge multicast-router":              {"name": "t012-probe-arg", "disabled": "yes"},
	"/interface/wireguard vrf":                        {"name": "t012-probe-arg", "disabled": "yes"},
	// A virtual AP of its own: the radio itself (wifi1, wlan1) has none.
	"/interface/wifi master-interface":     {"name": "t012-probe-arg", "master-interface": "wifi1", "disabled": "yes"},
	"/interface/wireless master-interface": {"name": "t012-probe-arg", "master-interface": "wlan1", "mode": "ap-bridge", "disabled": "yes"},
}

// argTarget adds the item of argTargets for an argument.
func (p *prober) argTarget(ctx context.Context, path string, args map[string]string) (*probeTarget, error) {
	id, err := p.addItem(ctx, probeItem{path, args})
	if err != nil {
		return nil, err
	}
	t := &probeTarget{path: path, id: id, created: true, addArgs: maps.Clone(args)}
	if t.values, err = p.item(ctx, t); err != nil {
		p.cleanup(ctx, t)
		return nil, err
	}
	t.json = p.jsonItem(ctx, t)
	return t, nil
}

// addItem adds an item, and signs a certificate (a reference to one takes
// only a certificate with its key).
func (p *prober) addItem(ctx context.Context, it probeItem) (string, error) {
	id, err := p.add(ctx, it.path, it.args)
	if ctx.Value(ofSetup{}) != nil {
		p.settled = time.Now().Add(referenceWait)
	}
	if err != nil || it.path != "/certificate" {
		return id, err
	}
	if _, _, err := p.r.run(ctx, "/certificate/sign", "=.id="+id); err != nil {
		p.r.run(context.WithoutCancel(ctx), "/certificate/remove", "=.id="+id)
		return "", fmt.Errorf("sign %s: %w", it.args["name"], err)
	}
	return id, nil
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
	own, hasOwn := p.setups[path]
	extras := probeExtras[path]
	if hasOwn {
		extras = nil
		for _, it := range own.Needs {
			extras = append(extras, probeItem{it.Menu, it.Set})
		}
	}
	for _, it := range extras {
		id, err := p.addItem(withSetup(ctx), it)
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
		if name, ok := targetNames[path]; ok && it["name"] != name || ownItemPaths[path] {
			continue
		}
		if o, ok := p.items[path]; ok && !slices.Contains(o.only, it[o.arg]) {
			continue
		}
		if safeToChange(it) && !strings.HasPrefix(it["name"], "t012-extra") && !p.ownInstead(path, it) {
			t := &probeTarget{path: path, id: it[".id"], values: it, setup: added}
			t.json = p.jsonItem(ctx, t)
			return t, nil
		}
	}
	if _, ok := targetNames[path]; ok {
		return fail(fmt.Errorf("%s: no %s to change", path, targetNames[path]))
	}
	// No item to change: add one, disabled where the menu has disabled.
	args := map[string]string{}
	setup := probeSetup[path]
	if hasOwn {
		setup.items, setup.args = nil, own.Set
	}
	for _, it := range setup.items {
		id, err := p.addItem(withSetup(ctx), it)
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
		id, err := p.addItem(ctx, probeItem{path, args})
		if err == nil {
			t := &probeTarget{path: path, id: id, created: true, setup: added, addArgs: maps.Clone(args)}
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

// remove removes an item the probe added. What a container leaves behind, such
// as its layer directory (a new container can take it again), goes too.
func (p *prober) remove(ctx context.Context, path, id string) {
	var dirs []string
	if path == "/container" {
		p.settleContainer(ctx, id)
		if it, err := p.item(ctx, &probeTarget{path: path, id: id}); err == nil {
			for _, k := range []string{"root-dir", "layer-dir"} {
				if d := strings.TrimPrefix(it[k], "/"); strings.HasPrefix(d, "t012") {
					dirs = append(dirs, d)
				}
			}
		}
	}
	_, _, err := p.r.run(ctx, path+"/remove", "=.id="+id)
	if err != nil && p.pointSomewhere(ctx, path, id) {
		_, _, err = p.r.run(ctx, path+"/remove", "=.id="+id)
	}
	if err != nil {
		p.failedRestores = append(p.failedRestores, fmt.Sprintf("%s %s: not removed: %v", path, id, err))
		return
	}
	for _, d := range dirs {
		// By id: a name with a comma (t012l1,t012l2, from atAdd) would be
		// two names. Gone already, or never made: nothing to put back.
		rows, _, _ := p.r.run(ctx, "/file/print", "?name="+d)
		for _, r := range rows {
			if r[".id"] != "" {
				p.r.run(ctx, "/file/remove", "=.id="+r[".id"])
			}
		}
	}
}

// reNoItem is what an argument has that names no item: RouterOS shows its own number.
var reNoItem = regexp.MustCompile(`^\*[0-9A-F]+$`)

// pointSomewhere gives an item that the probe added an item to name in each argument that
// names none, and tells whether there was one. /ipv6/nd/proxy takes an add without an
// interface, and no remove of that item: "could not get interface index for device".
func (p *prober) pointSomewhere(ctx context.Context, path, id string) bool {
	t := &probeTarget{path: path, id: id, created: true}
	it, err := p.item(ctx, t)
	if err != nil {
		return false
	}
	done := false
	for _, arg := range slices.Sorted(maps.Keys(it)) {
		a, ok := p.dump.get(path, arg)
		if !ok || !reNoItem.MatchString(it[arg]) {
			continue
		}
		done = slices.ContainsFunc(p.sampleValues(path, arg, a), func(v string) bool { return p.set(ctx, t, arg, v) == nil }) || done
	}
	return done
}

// settleContainer waits until a container the probe added is neither
// fetching, extracting nor starting (RouterOS refuses to remove it then),
// stopping it if it runs, for up to two minutes: the import of the archive
// (file=) takes seconds.
func (p *prober) settleContainer(ctx context.Context, id string) {
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); {
		it, err := p.item(ctx, &probeTarget{path: "/container", id: id})
		if err != nil {
			return
		}
		// 7.26 says it in status, 7.24 in flags; an item with neither a
		// status nor a flag of work in progress has settled.
		switch st := it["status"]; {
		case st == "running" || it["running"] == "true":
			p.r.run(ctx, "/container/stop", "=.id="+id) // then wait for stopped
		case !containerBusy(it):
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

// containerBusy tells whether a container is still at work: its status or
// a flag of that name says it fetches, imports or extracts its image, or
// starts or stops (7.24 and 7.26 show the flag downloading/extracting).
func containerBusy(it map[string]string) bool {
	for _, w := range []string{"downloading/extracting", "downloading", "pulling", "importing", "extracting",
		"starting", "stopping"} {
		if it["status"] == w || it[w] == "true" {
			return true
		}
	}
	return false
}

// importedTag waits until a container has imported its image and settled,
// and returns the tag it shows: "" where the import failed, or did not end
// within a minute, so that no verdict rests on an image that is not there.
func (p *prober) importedTag(ctx context.Context, id string) string {
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		it, err := p.item(ctx, &probeTarget{path: "/container", id: id})
		if err != nil || it["status"] == "error" || strings.Contains(it[".about"], "error") {
			return ""
		}
		if it["tag"] != "" && !containerBusy(it) && it["running"] != "true" {
			return it["tag"]
		}
		select {
		case <-ctx.Done():
			return ""
		case <-time.After(2 * time.Second):
		}
	}
	return ""
}

// effectWait is how long the probe waits after a write before it reads the
// effect back, so that work RouterOS starts on its own (a container
// importing another file) has begun.
var effectWait = 5 * time.Second

// cleanup removes what the probe added for a target.
func (p *prober) cleanup(ctx context.Context, t *probeTarget) {
	remove := func(path, id string) { p.remove(ctx, path, id) }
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

// set changes one argument of the target. A file renamed gets another id
// (RouterOS makes the id of a file from its name): the probe follows it by
// the new name, and the target remembers it was renamed. One found neither
// by its id nor by the new name (RouterOS wrote the name in another form) is
// a renameLost, which is no refusal.
func (p *prober) set(ctx context.Context, t *probeTarget, arg, value string) error {
	_, _, err := p.whenKnown(ctx, func() ([]map[string]string, map[string]string, error) {
		return p.r.run(ctx, append(append([]string{t.path + "/set"}, t.idArgs()...), "="+arg+"="+value)...)
	})
	if err != nil || renameArgs[t.path] != arg || t.id == "" {
		return err
	}
	if rows, _, err := p.r.run(ctx, t.path+"/print", "?.id="+t.id); err == nil && len(rows) == 1 {
		return nil // the same id
	}
	rows, _, err := p.r.run(ctx, t.path+"/print", "?"+arg+"="+value)
	if err != nil {
		return err
	}
	if len(rows) != 1 || rows[0][".id"] == "" {
		return &renameLost{path: t.path, id: t.id, name: value, n: len(rows)}
	}
	t.id, t.renamed = rows[0][".id"], true
	return nil
}

// renameLost: a rename RouterOS took, after which the item has another id
// and no item has the name written. The probe cannot put it back or remove
// it, which it reports with the name to look for.
type renameLost struct {
	path, id, name string
	n              int
}

func (e *renameLost) Error() string {
	return fmt.Sprintf("%s %s renamed to %s, taken, but no longer found by its id, and %d items of that name: "+
		"remove it by hand", e.path, e.id, e.name, e.n)
}

// renameArgs: the argument of a menu whose change gives the item another id.
var renameArgs = map[string]string{"/file": "name"}

// effectArgs: an argument RouterOS takes and reads back, but acts on only at
// the add, shown by another argument: a container changed to another file
// keeps the image (tag) it was added with.
var effectArgs = map[string]string{"/container file": "tag"}

// settle waits until RouterOS has done with the target (a container
// importing its image).
func (p *prober) settle(ctx context.Context, t *probeTarget) {
	if t.path == "/container" && t.id != "" {
		p.settleContainer(ctx, t.id)
	}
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

// restore puts an argument back as it was before the probe. One it cannot put back
// is reported at the end.
func (p *prober) restore(ctx context.Context, t *probeTarget, arg string) {
	p.restoreAll(ctx, t, []string{arg})
}

// putArgBack writes the old value of an argument, or takes the new one away when it had
// none; an unset is no restore of a value, it would leave the default in its place.
func (p *prober) putArgBack(ctx context.Context, t *probeTarget, arg string) error {
	if old := t.values[arg]; old != "" {
		return p.set(ctx, t, arg, old)
	}
	q := []string{t.path + "/unset", "=value-name=" + arg}
	if t.id != "" {
		q = append(q, "=numbers="+t.id)
	}
	_, _, first := p.r.run(ctx, q...)
	// A menu without the command can take !argument in a set (the CAPsMAN of WiFi), and
	// one with neither an empty value (an LTE APN). RouterOS also takes some and ignores
	// them, so each is read back.
	for i, way := range []func() error{
		func() error { return first },
		func() error { return p.clearBy(ctx, t, arg, "unset") },
		func() error { return p.clear(ctx, t, arg) },
	} {
		if way() != nil {
			continue
		}
		now, err := p.value(ctx, t, arg)
		if err == nil && now == "" {
			return nil
		}
		if first == nil && i == 0 {
			first = errors.New("taken, and print still shows a value")
		}
	}
	return first
}

// notPutBack is the line of the report for an argument that could not be put back.
func notPutBack(t *probeTarget, arg string, err error) string {
	what, by := "not restored", restoreCommand(t.path, t.id, map[string]string{arg: t.values[arg]})
	if t.values[arg] == "" {
		what, by = "not unset", unsetCommand(t.path, t.id, arg)
		if routerSays(reNoCommand, err) {
			by = clearCommand(t.path, t.id, arg)
		}
	}
	return fmt.Sprintf("%s: %s (%v); by hand: %s", itemArg(t, arg), what, err, by)
}

// itemArg names an argument of an item in the report.
func itemArg(t *probeTarget, arg string) string {
	return strings.TrimSpace(t.path+" "+t.id) + " " + arg
}

// clear empties an argument of a menu without unset (an LTE APN): an empty
// value, or none where RouterOS finds "" ambiguous (an interface).
func (p *prober) clear(ctx context.Context, t *probeTarget, arg string) error {
	err := p.set(ctx, t, arg, "")
	if err != nil && p.set(ctx, t, arg, "none") == nil {
		return nil
	}
	return err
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
	if why, err := p.noWayBackUnseen(ctx, t, arg); why != "" {
		b := argBehavior{Obs: obsUnknown, Why: why, Fixed: routerSays(reFixed, err)}
		if v, ok := t.json[arg]; ok {
			b.JSON = jsonType(v)
		}
		return b
	}
	defer p.restore(context.WithoutCancel(ctx), t, arg)
	var b argBehavior
	var read []string // read back after each sample alone
	prev, prevShown := t.values[arg]
	// write sets v and reads it back. RouterOS does not show some arguments
	// until another one is set (frame-types of a bridge without
	// vlan-filtering): hidden. One it reads back as before took the value
	// and ignored it.
	effect, hasEffect := effectArgs[t.path+" "+arg]
	guarded := ""
	write := func(v string) (got string, hidden bool, why string) {
		var before, beforeArg string
		if hasEffect {
			// Only an image that has imported can show whether a write
			// imports another one.
			if before = p.importedTag(ctx, t.id); before == "" {
				return "", false, "the container's image did not import (no tag): nothing to compare"
			}
			if it, err := p.item(ctx, t); err == nil {
				beforeArg = it[arg]
			}
		}
		t.renamed = false
		if err := p.set(ctx, t, arg, v); err != nil {
			var lost *renameLost
			if errors.As(err, &lost) {
				b.Fixed = true // the old id is gone
				return "", false, err.Error()
			}
			b.Fixed = b.Fixed || routerSays(reFixed, err)
			if ofGuard(err) {
				guarded = "order not measured: " + err.Error()
			}
			return "", false, refusedWhy(v, err)
		}
		if t.renamed {
			// Taken, but the item has another id: the provider, which
			// changes an item by its id, loses it.
			b.Fixed = true
		}
		var after string
		if hasEffect {
			time.Sleep(effectWait)
			if after = p.importedTag(ctx, t.id); after == "" {
				return "", false, v + " written: the container shows no imported image (no tag) after it"
			}
		}
		it, err := p.item(ctx, t)
		if err != nil {
			return "", false, err.Error()
		}
		if got, shown := it[arg]; hasEffect && shown && holds(got, v) && got != beforeArg && after == before {
			b.Ignored = true
			return got, false, fmt.Sprintf("%s written and read back, but %s still %q", v, effect, before)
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
	if why != "" && (b.Fixed || b.Ignored) && t.created {
		// Not changed after the add: add items with the values instead.
		return p.atAdd(ctx, t, arg, samples, b, why)
	}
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
	if why != "" && (b.Fixed || b.Ignored) && t.created {
		// The first sample was the value it was added with.
		return p.atAdd(ctx, t, arg, samples, b, why)
	}
	if list {
		// The verdict stands; the second value, if taken, gives the order.
		if why == "" && !hidden2 {
			read = append(read, got)
			b.Order, b.Dup, b.DupErr, why = p.order(ctx, t, arg, samples, read)
			return finish(obsList, why)
		}
		return finish(obsList, guarded)
	}
	if why != "" {
		return finish(obsUnknown, why)
	}
	read = append(read, got)
	if err := p.set(ctx, t, arg, samples[0]+","+samples[1]); ofGuard(err) {
		return finish(obsUnknown, err.Error())
	} else if err != nil {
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
		b.Order, b.Dup, b.DupErr, why = p.order(ctx, t, arg, samples, read)
		return finish(obsBoth, why)
	case two == got || two == samples[0] || two == samples[1]:
		// Taken but not made, or made as one of the values: one value.
		return finish(obsSingle, "")
	}
	return finish(obsUnknown, fmt.Sprintf("%s,%s written, %q read back", samples[0], samples[1], two))
}

// reFixed matches RouterOS refusing any change of an argument after the
// add ("Can't change interface, please create new config" of a graphing
// interface, "cannot change layer-dir" of a container), and a menu without
// set (SSH keys), and "trying to change read only certificate parameter".
var reFixed = regexp.MustCompile(`(?i)can't change|cannot change|create new config|no such command|read only`)

// atAddArgs replace arguments the target was added with in the items atAdd
// adds next to it, where two items cannot share them.
var atAddArgs = map[string]map[string]string{
	"/container": {"interface": "t012-extra2", "root-dir": "t012-probe-add"},
}

// atAdd decides on an argument RouterOS does not change after the add (or
// takes and ignores) the way probeArg does, but on new items next to the
// target, added with the target's arguments and a sample each, and removed
// at once: "v1,v2" refused is one value; read back as the values one by one
// read back, or an array in scripting, a list.
func (p *prober) atAdd(ctx context.Context, t *probeTarget, arg string, samples []string, b argBehavior,
	why string) argBehavior {
	b.Why = why
	if t.addArgs == nil || len(samples) < 2 {
		b.Obs = obsUnknown
		if len(samples) < 2 {
			b.Why = why + "; one sample value only, for a new item"
		}
		return b
	}
	cleanCtx := context.WithoutCancel(ctx)
	effect, hasEffect := effectArgs[t.path+" "+arg]
	var effects []string // the effect each new item shows (a container's imported tag)
	add := func(v string) (read, ty string, err error) {
		args := maps.Clone(t.addArgs)
		for k, val := range atAddArgs[t.path] {
			if k != arg {
				args[k] = val
			}
		}
		if _, ok := args["name"]; ok {
			args["name"] = "t012-probe-add"
		}
		args[arg] = v
		id, err := p.add(ctx, t.path, args)
		if err != nil {
			return "", "", err
		}
		defer p.remove(cleanCtx, t.path, id)
		n := &probeTarget{path: t.path, id: id}
		if hasEffect && effect == "tag" && t.path == "/container" {
			effects = append(effects, p.importedTag(ctx, id))
		}
		it, err := p.item(ctx, n)
		if err != nil {
			return "", "", err
		}
		ty, _ = p.typeOf(ctx, n, arg)
		return it[arg], ty, nil
	}
	b.Obs = obsUnknown
	var read []string
	for _, v := range samples {
		r, ty, err := add(v)
		if err != nil {
			b.Why = fmt.Sprintf("%s; a new item with %s", why, refusedWhy(v, err))
			return b
		}
		if ty == "array" {
			b.Obs, b.Why = obsList, ""
		}
		read = append(read, r)
	}
	b.Values = samples
	if !slices.Equal(read, samples) {
		b.Read = read
	}
	switch {
	case hasEffect:
		// What the value does, not its echo: the new items imported
		// different images.
		if b.Ignored && len(effects) >= 2 && effects[0] != "" && effects[1] != "" && effects[0] != effects[1] {
			b.Fixed = true
		}
	case b.Ignored && read[0] != read[1]:
		// Taken and ignored after the add, but taken at the add: for the
		// provider the same as refused, a change that needs a new item.
		b.Fixed = true
	}
	if b.Obs == obsList {
		return b
	}
	two, ty, err := add(samples[0] + "," + samples[1])
	switch {
	case ofGuard(err):
		b.Why = fmt.Sprintf("%s; a new item with both: %v", why, err)
	case err != nil:
		b.Obs, b.Why = obsSingle, ""
	case ty == "array" || two == read[0]+","+read[1]:
		b.Obs, b.Why = obsBoth, ""
		if ty == "array" {
			b.Obs = obsList
		}
	case two == read[0] || two == read[1] || strings.Contains(two, samples[0]+","+samples[1]):
		// One of them, or both as one value (a path /a,b).
		b.Obs, b.Why = obsSingle, ""
	default:
		b.Why = fmt.Sprintf("%s; a new item with %s,%s read back %q", why, samples[0], samples[1], two)
	}
	return b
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
		if ofGuard(err) {
			return finish(obsUnknown, "one sample value only; "+err.Error())
		}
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
// ignore (ignored: kept as written, but a reorder does nothing). What takes a
// write that the guard of the probe refuses stays empty, and why says so.
func (p *prober) order(ctx context.Context, t *probeTarget, arg string, s, read []string) (order, dup, dupErr, why string) {
	var lastErr, guarded error
	try := func(v string) (string, bool) {
		if lastErr = p.set(ctx, t, arg, v); lastErr != nil {
			if ofGuard(lastErr) {
				guarded = lastErr
			}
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
	if guarded != nil {
		order, why = "", "order not measured: "+guarded.Error()
	}
	got, ok = try(s[0] + "," + s[0])
	switch {
	case ofGuard(lastErr):
		why = strings.TrimPrefix(why+"; duplicates not measured: "+lastErr.Error(), "; ")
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
	return order, dup, dupErr, why
}

// refusedWhy says that a value was refused, and whether by RouterOS.
func refusedWhy(v string, err error) string {
	if ofGuard(err) {
		return v + " not written: " + err.Error()
	}
	return fmt.Sprintf("%s refused: %v", v, err)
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
// would fetch its image from the network, /ip/service (probed with -access)
// has no add, and users, groups, certificates and SSH keys are added only
// as the probe's own items (ownItemPaths), with -access. Files are added as
// a user would: a new file has nothing of the router's.
var freshSkip = map[string]bool{"/container": true, "/system/routerboard/settings": true, "/ip/service": true,
	"/user": true, "/user/group": true, "/certificate": true, "/user/ssh-keys": true}

// leastItem is an item with no argument but those that add refuses to go without,
// and disabled.
type leastItem struct {
	id               string
	args             map[string]string
	required, filled []string        // as in menuFresh
	fromSetup        map[string]bool // the arguments whose value the setup of the menu gives
}

// addLeast adds such an item. given are values for a menu that needs some.
func (p *prober) addLeast(ctx context.Context, path string, dump syntaxDump, given map[string]string) (leastItem, error) {
	l := leastItem{args: map[string]string{}, fromSetup: map[string]bool{}}
	if _, ok := dump.get(path, "disabled"); ok {
		l.args["disabled"] = "yes"
	}
	setupGiven := false
	for range 12 {
		id, err := p.add(ctx, path, l.args)
		if err == nil {
			l.id = id
			return l, nil
		}
		names, sure := missingArgs(err, path, dump, l.args)
		if len(names) == 0 && !setupGiven && len(given) > 0 {
			// The error names nothing: give what the menu is known to need.
			setupGiven = true
			for k, v := range given {
				if l.args[k] == "" {
					l.args[k], l.fromSetup[k] = v, true
					l.filled = append(l.filled, k)
				}
			}
			continue
		}
		if len(names) == 0 {
			return l, err
		}
		if !sure {
			names = givenOf(names, given)
		}
		for _, n := range names {
			v := given[n]
			if v != "" {
				l.fromSetup[n] = true
			} else {
				a, ok := dump.get(path, n)
				s := p.sampleValues(path, n, a)
				if !ok || len(s) == 0 {
					return l, fmt.Errorf("%w (no sample value for %s)", err, n)
				}
				v = s[0]
			}
			l.args[n] = v
			if sure {
				l.required = append(l.required, n)
			} else {
				l.filled = append(l.filled, n)
			}
		}
	}
	return l, errors.New("could not add an item")
}

// givenOf leaves those of names that the setup of the menu gives, or all if it gives none. An error that only mentions
// arguments can name two of which RouterOS takes one ("must set either vpls-id or cisco-static-id").
func givenOf(names []string, given map[string]string) []string {
	var out []string
	for _, n := range names {
		if given[n] != "" {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return names
	}
	return out
}

// fresh adds an item to a menu as a user would, with no argument but those
// add refuses to go without (and disabled where the menu has it), to learn
// which arguments add requires and which values RouterOS gives an item
// nobody set. A second item, with the second sample of each required
// argument, tells a value RouterOS picks (bridge1, bridge2; a MAC address)
// from a default. Both are removed again. ok is false for a menu without
// items (/ip/dns) or without add, which has nothing to add.
func (p *prober) fresh(ctx context.Context, path string, dump syntaxDump) (m menuFresh, ok bool) {
	rows, _, err := p.r.run(ctx, path+"/print")
	if err != nil {
		return menuFresh{Why: "print: " + err.Error()}, true
	}
	if len(rows) == 1 && rows[0][".id"] == "" {
		return menuFresh{}, false
	}
	setup := p.setupOf(path, false)
	var added []string // items removed afterwards, setup items first
	defer func() {
		cleanCtx := context.WithoutCancel(ctx)
		for i := len(added) - 1; i >= 0; i-- {
			path, id, _ := strings.Cut(added[i], " ")
			p.cleanup(cleanCtx, &probeTarget{path: path, id: id, created: true})
		}
	}()
	for _, it := range setup.Needs {
		id, err := p.addItem(withSetup(ctx), probeItem{it.Menu, it.Set})
		if err != nil {
			return menuFresh{Why: fmt.Sprintf("setup %s: %v", it.Menu, err)}, true
		}
		added = append(added, it.Menu+" "+id)
	}
	least, err := p.addLeast(ctx, path, dump, setup.Set)
	if routerSays(reNoCommand, err) { // The router makes the items (/queue/interface).
		return menuFresh{}, false
	}
	if err != nil {
		return menuFresh{Why: err.Error()}, true
	}
	args, first := least.args, least.id
	m.Required, m.Filled = least.required, least.filled
	added = append(added, path+" "+first)
	t1 := &probeTarget{path: path, id: first}
	it1, err := p.item(ctx, t1)
	if err != nil {
		return menuFresh{Why: err.Error()}, true
	}
	j1 := p.jsonItem(ctx, t1)
	args2 := maps.Clone(args)
	for k := range args {
		if a, ok := dump.get(path, k); ok && k != "disabled" && !least.fromSetup[k] {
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
	m.Late = p.late(ctx, path, dump, setup, args, &added)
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
		// Two items added in one second have the same time.
		fv.Picked = m.Compared && it2[arg] != v || p.isNow(ctx, v)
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
			if c != "ether1" && c != "lo" && (routerObjects[c] || isTestItem(arg, c)) {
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
		if !strings.HasPrefix(path, "/") || path == "/path" || skipPath(path) || hardwareSkip(path, "") {
			continue
		}
		for tf, mt := range providerArgs(res.Schema, routeros.AttributeDrift(numeric, path)) {
			a, ok := dump.get(path, mt)
			if !ok || seen[path+" "+mt] || hardwareSkip(path, mt) || skipArg(path, mt) {
				continue
			}
			if only, ok := onlyArgs[path]; ok && !only[mt] {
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

// menuCandidates adds to the candidates of a menu every argument that may take a
// list by its syntax: those the generator asks for (asksList), and the lists, for
// the order. The provider need not have the menu.
func menuCandidates(dump syntaxDump, path string, have []probeCandidate) []probeCandidate {
	out := slices.Clone(have)
	for _, arg := range dump.args(path) {
		a, _ := dump.get(path, arg)
		t := classify(arg, a)
		only, few := onlyArgs[path]
		if !t.List && !t.Unknown && !t.asksList() || hardwareSkip(path, arg) || skipArg(path, arg) || few && !only[arg] ||
			slices.ContainsFunc(out, func(c probeCandidate) bool { return c.arg == arg }) {
			continue
		}
		out = append(out, probeCandidate{tf: snake(arg), arg: arg})
	}
	slices.SortFunc(out, func(a, b probeCandidate) int { return strings.Compare(a.arg, b.arg) })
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
		if !strings.HasPrefix(path, "/") || path == "/path" || skipPath(path) || freshSkip[path] ||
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
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM) // CI cancels with SIGTERM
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
	case *hardware != "" && *accessProbe:
		return errors.New("-access changes the menus of access to the router: only on a CHR, not with -hardware")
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
		if err := checkHardwareBoard(*hardware, rows[0]["board-name"]); err != nil {
			return err
		}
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
	files := filesOf(version)
	own, err := loadProbeParts(resourcesDir)
	if err != nil {
		return err
	}
	if err := checkCareful(own.careful, dumps); err != nil {
		return err
	}
	if p.r, err = newCarefulRouter(router, own.careful, dump); err != nil {
		return err
	}
	p.setups, p.items = own.setups, own.items
	if p.menus, err = menusOf(version); err != nil {
		return err
	}
	if p.undo, err = loadUndo(p.menus); err != nil {
		return err
	}
	p.dump = dump
	cands := probeCandidates(dump, version)
	fresh := freshPaths(dump)
	menus := strings.FieldsFunc(*probeMenus, func(r rune) bool { return r == ',' || r == ' ' })
	asked := len(menus) > 0
	if asked && filter != "" {
		return errors.New("-menu names whole menus and -f the start of a path: give one of them")
	}
	existing := len(menus) == 1 && (menus[0] == existingMenus || menus[0] == everyMenu)
	if existing {
		name := menus[0]
		if p.menus == nil {
			return fmt.Errorf("-menu %s needs what RouterOS %s can unset: run -menu-dump %s first", name, version, version)
		}
		cleared, err := loadCleared(files.cleared)
		if err != nil {
			return err
		}
		arguments := 0
		menus, arguments = providerMenus(name, routeros.Provider().ResourcesMap, dump, p.menus, cleared)
		if len(menus) == 0 {
			return fmt.Errorf("-menu %s: every argument has a measurement", name)
		}
		log.Printf("-menu %s: %d menus of the provider for %d arguments", name, len(menus), arguments)
	}
	menus, skipped, err := askedMenus(menus, dumps, version)
	if err != nil {
		return err
	}
	// The menus where every argument is probed, and what clears it.
	whole := map[string]bool{}
	for _, path := range slices.Concat(own.menus, menus) {
		if len(dump.args(path)) == 0 || skipPath(path) || hardwareSkip(path, "") {
			continue
		}
		whole[path] = true
		cands[path] = menuCandidates(dump, path, cands[path])
		if !freshSkip[path] {
			fresh[path] = true
		}
	}
	wanted := func(path string) bool {
		if asked {
			return slices.Contains(menus, path)
		}
		return strings.HasPrefix(path, filter)
	}
	all := filter == "" && !asked
	res, err := files.kept(wanted, all)
	if err != nil {
		return err
	}
	// Until the last menu the files keep the lines of those that are not done yet.
	old, err := files.kept(func(string) bool { return false }, false)
	if err != nil && !all {
		return err
	}
	if p.samples, err = loadSamples(samplesFile); err != nil {
		return err
	}
	var paths []string
	for path := range cands {
		if wanted(path) {
			paths = append(paths, path)
		}
	}
	for path := range fresh {
		if _, ok := cands[path]; !ok && wanted(path) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return p.probeMenus(ctx, probeRun{
		version: version, files: files, dump: dump, res: res, old: old,
		paths: paths, cands: cands, fresh: fresh, whole: whole, skipped: skipped,
		asked: asked, existing: existing, gone: func() error { return router.lost },
	})
}

// probeRun is what a run of the probe asks, and where it keeps the answers.
type probeRun struct {
	version string
	files   probeFiles
	dump    syntaxDump
	res     probeResults // of the menus that are not asked
	old     probeResults // of an earlier run, also of those that are
	paths   []string     // the menus, in the order of the run
	cands   map[string][]probeCandidate
	fresh   map[string]bool   // where it adds an item
	whole   map[string]bool   // where it asks each argument, and what clears it
	skipped map[string]string // why it asks a menu nothing
	// asked: the menus have names, so each needs a measurement; existing: at least one does.
	asked, existing bool
	gone            func() error // the error that ended the connection
}

// probeMenus probes one menu after the other, and writes the files after each.
func (p *prober) probeMenus(ctx context.Context, run probeRun) error {
	version, files, dump, res, old := run.version, run.files, run.dump, run.res, run.old
	paths, cands, fresh, whole := run.paths, run.cands, run.fresh, run.whole
	var unprobed, tried, without, lost []string
	defer func() {
		if len(lost) > 0 {
			log.Printf("%d answer(s) of an earlier run that this one has not. Their lines are gone from the files: put them back, unless they were wrong:\n  %s",
				len(lost), strings.Join(lost, "\n  "))
		}
	}()
	for _, path := range slices.Sorted(maps.Keys(run.skipped)) {
		res.skip(path, dump, run.skipped[path])
		unprobed = append(unprobed, fmt.Sprintf("%s: skipped (%s)", path, run.skipped[path]))
	}
	written := 0
	for _, path := range paths {
		if ctx.Err() != nil || run.gone() != nil {
			break
		}
		one := newProbeResults()
		if fresh[path] {
			if m, ok := p.fresh(ctx, path, dump); ok {
				one.menus[path] = m
				if !m.Added {
					unprobed = append(unprobed, fmt.Sprintf("%s: no new item (%s)", path, m.Why))
				}
			}
		}
		if len(cands[path]) > 0 && ctx.Err() == nil {
			p.guardedMenu(ctx, path, dump, cands[path], one.args, &unprobed)
		}
		notCleared := false
		if whole[path] && ctx.Err() == nil {
			whys, try := p.clearInto(ctx, path, dump, one.cleared)
			unprobed = append(unprobed, whys...)
			if run.asked && try {
				tried = append(tried, path)
				notCleared = len(whys) > 0 && !measured(one.cleared)
			}
		}
		if whole[path] && ctx.Err() == nil {
			maps.Copy(one.addresses, p.addresses(ctx, path, dump))
			for _, key := range slices.Sorted(maps.Keys(one.addresses)) {
				if a := one.addresses[key]; len(a.shown) == 0 {
					unprobed = append(unprobed, fmt.Sprintf("%s: not asked for addresses (%s)", key, a.why))
				}
			}
		}
		if whole[path] && ctx.Err() == nil {
			p.inUse(ctx, path, dump)
			p.readOthersAfter(ctx, path, dump) // The last one, as it can leave a value behind.
			maps.Copy(one.reads, p.takeReads())
		}
		if notCleared && !answersEnough(one) {
			without = append(without, path)
		}
		if ctx.Err() != nil || run.gone() != nil {
			break // The menu is not done.
		}
		lost = append(lost, res.take(one, old, path)...)
		if err := files.write(version, res.over(old)); err != nil {
			return errors.Join(err, errors.New(restoreReport(p.failedRestores)))
		}
		written++
	}
	stopped := run.gone()
	if stopped == nil {
		stopped = ctx.Err()
	}
	if stopped != nil {
		return fmt.Errorf("stopped (%w), %d of %d menus written; %s", stopped, written, len(paths), restoreReport(p.failedRestores))
	}
	return errors.Join(p.finish(files, version, res, unprobed), nothingMeasured(tried, without, run.existing))
}

// guardedMenu probes a menu behind its guard (pathGuards), if it has one,
// whose undo runs even if the probe panics.
func (p *prober) guardedMenu(ctx context.Context, path string, dump syntaxDump, cands []probeCandidate,
	seen map[string]argBehavior, unprobed *[]string) {
	if g, ok := pathGuards[path]; ok {
		undo, err := g(p, ctx, dump)
		if err != nil {
			*unprobed = append(*unprobed, fmt.Sprintf("%s: not probed (%v)", path, err))
			for _, cand := range cands {
				seen[path+" "+cand.arg] = argBehavior{Obs: obsUnknown, Why: fmt.Sprintf("not probed (%v)", err)}
			}
			return
		}
		if undo != nil {
			defer func() {
				if err := undo(context.WithoutCancel(ctx)); err != nil {
					p.failedRestores = append(p.failedRestores, err.Error())
				}
			}()
		}
	}
	p.probeMenu(ctx, path, dump, cands, seen, unprobed)
}

// probeMenu probes the candidates of one menu on its target, or on an item
// of their own (argTargets, argItems).
func (p *prober) probeMenu(ctx context.Context, path string, dump syntaxDump, cands []probeCandidate,
	seen map[string]argBehavior, unprobed *[]string) {
	none := func(err error) {
		*unprobed = append(*unprobed, fmt.Sprintf("%s: no item to probe (%v)", path, err))
		for _, cand := range cands {
			seen[path+" "+cand.arg] = argBehavior{Obs: obsUnknown, Why: fmt.Sprintf("no item to probe (%v)", err)}
		}
	}
	t, err := p.target(ctx, path, dump)
	if err != nil {
		none(err)
		return
	}
	compare, err := p.asBefore(ctx, t, dump)
	if err != nil {
		none(err)
		p.cleanup(context.WithoutCancel(ctx), t)
		return
	}
	defer func() {
		compare(context.WithoutCancel(ctx))
		p.cleanup(context.WithoutCancel(ctx), t)
	}()
	for _, cand := range cands {
		if ctx.Err() != nil {
			break
		}
		if why, ok := p.leaveAlone[path+" "+cand.arg]; ok {
			*unprobed = append(*unprobed, fmt.Sprintf("%s %s: not probed (%s)", path, cand.arg, why))
			seen[path+" "+cand.arg] = argBehavior{Obs: obsUnknown, Why: "not probed (" + why + ")"}
			continue
		}
		a, _ := dump.get(path, cand.arg)
		samples := p.sampleValues(path, cand.arg, a)
		line, _ := samplesFor(p.samples, path, cand.arg)
		b := argBehavior{Obs: obsUnknown, Why: "no sample value"}
		if v, ok := t.json[cand.arg]; ok {
			b.JSON = jsonType(v)
		}
		if item, ok := argItems[path+" "+cand.arg]; ok && len(samples) > 0 {
			if own, with, check, err := item(p, ctx); err != nil {
				b.Why = fmt.Sprintf("no item for it (%v)", err)
			} else {
				if with == nil {
					with = line.with
				}
				if compare, err := p.asBefore(ctx, own, dump); err != nil {
					b.Why = fmt.Sprintf("no item for it (%v)", err)
				} else {
					b = p.probeWith(ctx, own, cand.arg, samples, with)
					compare(context.WithoutCancel(ctx))
				}
				if check != nil {
					if err := check(context.WithoutCancel(ctx)); err != nil {
						p.failedRestores = append(p.failedRestores, err.Error())
					}
				}
			}
		} else if args, ok := argTargets[path+" "+cand.arg]; ok && len(samples) > 0 {
			if own, err := p.argTarget(ctx, path, args); err != nil {
				b.Why = fmt.Sprintf("no item of its own (%v)", err)
			} else {
				b = p.probeWith(ctx, own, cand.arg, samples, line.with)
				p.cleanup(context.WithoutCancel(ctx), own)
			}
		} else if len(samples) > 0 {
			b = p.probeWith(ctx, t, cand.arg, samples, line.with)
		}
		if b.Obs == obsUnknown {
			*unprobed = append(*unprobed, fmt.Sprintf("%s %s: no verdict (%s)", path, cand.arg, b.Why))
		}
		if b.jsonDisagrees() {
			log.Printf("%s %s: the probe says %s, print .json %s", path, cand.arg, b.Obs, b.JSON)
		}
		seen[path+" "+cand.arg] = b
	}
	log.Printf("%s: %d argument(s)", path, len(cands))
}

// probeFiles are the files of a release that the probe writes.
type probeFiles struct{ lists, added, cleared, addresses, reads string }

func filesOf(version string) probeFiles {
	return probeFiles{filepath.Join(listsDir, version+".txt"), filepath.Join(addedDir, version+".txt"),
		filepath.Join(clearedDir, version+".txt"), filepath.Join(addressesDir, version+".txt"),
		filepath.Join(readsDir, version+".txt")}
}

// probeResults is what is in them.
type probeResults struct {
	args      map[string]argBehavior // "path argument"
	menus     map[string]menuFresh
	cleared   map[string]clearBehavior  // "path argument"
	addresses map[string]addressAnswers // "path argument"
	reads     map[string]readAnswers    // "path argument"
}

func newProbeResults() probeResults {
	return probeResults{map[string]argBehavior{}, map[string]menuFresh{}, map[string]clearBehavior{}, map[string]addressAnswers{},
		map[string]readAnswers{}}
}

func (r probeResults) add(o probeResults) {
	maps.Copy(r.args, o.args)
	maps.Copy(r.menus, o.menus)
	maps.Copy(r.cleared, o.cleared)
	maps.Copy(r.addresses, o.addresses)
	maps.Copy(r.reads, o.reads)
}

// skip gives the reason why a menu was not probed. What an earlier run measured stays.
func (r probeResults) skip(path string, dump syntaxDump, why string) {
	if !r.menus[path].Added {
		r.menus[path] = menuFresh{Why: why}
	}
	for arg, b := range leftAlone(path, dump, "", why) {
		if was := r.cleared[path+" "+arg].Obs; was == "" || was == clearUnknown {
			r.cleared[path+" "+arg] = b
		}
	}
}

// drop removes a menu.
func (r probeResults) drop(path string) {
	of := func(key string) bool { menu, _, _ := strings.Cut(key, " "); return menu == path }
	maps.DeleteFunc(r.args, func(k string, _ argBehavior) bool { return of(k) })
	maps.DeleteFunc(r.menus, func(k string, _ menuFresh) bool { return of(k) })
	maps.DeleteFunc(r.cleared, func(k string, _ clearBehavior) bool { return of(k) })
	maps.DeleteFunc(r.addresses, func(k string, _ addressAnswers) bool { return of(k) })
	maps.DeleteFunc(r.reads, func(k string, _ readAnswers) bool { return of(k) })
}

// take adds the answers of a menu that is done in the place of those of earlier runs (old), and
// tells which of these are gone.
func (r probeResults) take(one, old probeResults, path string) []string {
	lost := old.lost(one, path)
	r.add(one)
	old.drop(path)
	return lost
}

// lost tells which answers of a menu r has and now, from another run, has not: a value that is
// refused today, or that an own part no longer allows. Their lines go from the files, and a
// reason in their place looks as if nobody had ever known. Of an answer that is there in part it
// names what is missing.
func (r probeResults) lost(now probeResults, path string) []string {
	var out []string
	check := func(key, question string, was, is bool) {
		if menu, _, _ := strings.Cut(key, " "); menu == path && was && !is {
			out = append(out, key+": "+question)
		}
	}
	// each compares the answers to one question by what was asked, the values that were written.
	each := func(key, question string, was, is map[string]string) {
		if len(is) == 0 {
			check(key, question, len(was) > 0, false)
			return
		}
		for asked := range was {
			_, ok := is[asked]
			check(key, question+", for "+strconv.Quote(asked), true, ok)
		}
	}
	for key, a := range r.args {
		b, ok := now.args[key]
		if ok = ok && b.Obs != obsUnknown; !ok {
			check(key, "whether it is a list (lists/)", a.Obs != obsUnknown, false)
		} else {
			check(key, "the order of a list (order= in lists/)", a.Order != "", b.Order != "")
			check(key, "a value twice in a list (dup= in lists/)", a.Dup != "", b.Dup != "")
			for _, v := range a.Values {
				check(key, "whether it takes "+strconv.Quote(v)+" (values= in lists/)", a.Obs != obsUnknown, slices.Contains(b.Values, v))
			}
		}
		if ok || a.Obs == obsUnknown { // else the line above says it
			check(key, "its type in print .json (json= in lists/)", a.JSON != "", b.JSON != "")
		}
	}
	for key, m := range r.menus {
		b := now.menus[key]
		if !b.Added {
			check(key, "what add requires, and what a new item has (added/)", m.Added, false)
			continue
		}
		check(key, "which values of a new item RouterOS picks (compared in added/)", m.Compared, b.Compared)
		for arg := range m.Values {
			_, ok := b.Values[arg]
			check(key+" "+arg, "what a new item has of it (added/)", true, ok)
		}
	}
	for key, a := range r.cleared {
		b := now.cleared[key]
		if b.Obs == "" || b.Obs == clearUnknown {
			check(key, "what clears it (cleared/)", a.Obs != clearUnknown, false)
			continue
		}
		for _, item := range a.Items {
			check(key, "what clears it on the item "+strconv.Quote(item)+" (cleared/)", true, slices.Contains(b.Items, item))
		}
	}
	for key, a := range r.addresses {
		each(key, "the forms of an address (addresses/)", a.shown, now.addresses[key].shown)
	}
	for key, a := range r.reads {
		b := now.reads[key]
		each(key, "what it shows after a write (reads/)", a.shown, b.shown)
		each(key, "what a new item shows (new@ in reads/)", a.fresh, b.fresh)
		for menu := range a.gone {
			_, ok := b.gone[menu]
			check(key, "what is left when its item of "+menu+" is removed (reads/)", true, ok)
		}
		for by := range a.by {
			// Kept after every write is an answer about each of them, and so is a change about those that kept it.
			_, ok := b.by[by]
			_, kept := b.by[byAny]
			_, not := b.by[byNot]
			check(key, "what a write of another setting does to it, "+byMark+by+" (reads/)", by != byNot, ok || kept || by == byAny && len(b.by) > 0 && !not)
		}
	}
	slices.Sort(out)
	return out
}

// over is r, and what only o has.
func (r probeResults) over(o probeResults) probeResults {
	out := newProbeResults()
	if o.args != nil {
		out.add(o)
	}
	out.add(r)
	return out
}

// write writes the files of a release.
func (files probeFiles) write(version string, res probeResults) error {
	for _, file := range []string{files.lists, files.added, files.cleared, files.addresses, files.reads} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
	}
	if err := errors.Join(writeLists(files.lists, version, res.args), writeAdded(files.added, version, res.menus)); err != nil {
		return err
	}
	var errs []error
	if len(res.cleared) > 0 {
		errs = append(errs, writeCleared(files.cleared, version, res.cleared))
	}
	if len(res.addresses) > 0 {
		errs = append(errs, writeAddresses(files.addresses, version, res.addresses))
	}
	if len(res.reads) > 0 {
		errs = append(errs, writeReads(files.reads, version, res.reads))
	}
	return errors.Join(errs...)
}

// finish writes the files with what the probe saw, and reports.
func (p *prober) finish(files probeFiles, version string, res probeResults, unprobed []string) error {
	if err := files.write(version, res); err != nil {
		return err
	}
	wrote := files.lists + " and " + files.added
	if len(res.cleared) > 0 {
		wrote += " and " + files.cleared
	}
	if len(res.addresses) > 0 {
		wrote += " and " + files.addresses
	}
	if len(res.reads) > 0 {
		wrote += " and " + files.reads
	}
	log.Printf("wrote %s; no verdict:", wrote)
	for _, u := range unprobed {
		log.Printf("  %s", u)
	}
	if n := uniqueSorted(p.notCompared); len(n) > 0 {
		log.Printf("%d argument(s) of items that were there before not compared, as neither print nor get shows them; the probe has not written them:", len(n))
		for _, key := range n {
			log.Printf("  %s", key)
		}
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

// kept is what -list-probe keeps of the files it rewrites: the lines of the
// menus that are not wanted, or nothing when it probes all of them. A file that
// cannot be read stops the probe, which would otherwise drop the other menus.
func (files probeFiles) kept(wanted func(path string) bool, all bool) (probeResults, error) {
	res := newProbeResults()
	if all {
		return res, nil
	}
	menuOf := func(key string) string {
		path, _, _ := strings.Cut(key, " ")
		return path
	}
	bad := func(err error) (probeResults, error) {
		return probeResults{}, fmt.Errorf("%w: fix the file, or probe every path (no -f, no -menu)", err)
	}
	args, err := loadArgBehaviors(files.lists)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return bad(err)
	}
	menus, err := loadAdded(files.added)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return bad(err)
	}
	cleared, err := loadCleared(files.cleared)
	if err != nil {
		return bad(err)
	}
	for k, v := range args {
		if !wanted(menuOf(k)) {
			res.args[k] = v
		}
	}
	for k, v := range menus {
		if !wanted(k) {
			res.menus[k] = v
		}
	}
	for k, v := range cleared {
		if !wanted(menuOf(k)) {
			res.cleared[k] = v
		}
	}
	addresses, err := loadAddresses(files.addresses)
	if err != nil {
		return bad(err)
	}
	for k, v := range addresses {
		if !wanted(menuOf(k)) {
			res.addresses[k] = v
		}
	}
	reads, err := loadReads(files.reads)
	if err != nil {
		return bad(err)
	}
	for k, v := range reads {
		if !wanted(menuOf(k)) {
			res.reads[k] = v
		}
	}
	return res, nil
}

// restoreReport says what the probe could not put back on the router, each line once.
func restoreReport(failed []string) string {
	failed = uniqueSorted(slices.Clone(failed))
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
