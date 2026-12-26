package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// addresses/<version>.txt has what RouterOS made of each way to write an address, for
// each argument that takes one. The syntax does not tell: src-address of a bridge filter
// refuses 192.0.2.77/24, and arp-src-address of the same rule keeps it.
const addressesDir = "tools/schema_changes/addresses"

// The questions: a single address, an address that is not the first of its network, a
// single one with its length, and the network in another way of writing.
var (
	addressesV4 = []string{"192.0.2.1", "192.0.2.77/24", "192.0.2.1/32", "192.0.2.0/255.255.255.0"}
	addressesV6 = []string{"2001:db8::1", "2001:db8::77/64", "2001:db8::1/128", "2001:DB8:0::/64", "2001:DB8:0:0::1"}
	// where the syntax has an interface behind the address
	addressesZone = []string{"192.0.2.1%bridge", "fe80::1%bridge", "FE80:0:0::1%bridge"}
)

// addressName is no address. An argument that takes it takes more than addresses.
const addressName = "router.example"

const addressRefused = "refused"

func addressesAsked() []string {
	return slices.Concat(addressesV4, addressesV6, addressesZone, []string{addressName})
}

// addressAnswers is what RouterOS showed after each value, or refused.
type addressAnswers struct {
	shown map[string]string
	why   string // without an answer
}

// The console says of an IPv6 address only this, and of some other values, too.
const undocumented = "see documentation"

var reAddressArg = regexp.MustCompile(`address|host|server|gateway`)

// addressQuestions are the values to ask an argument for, if it takes an address.
func addressQuestions(arg string, a argSyntax) []string {
	text := syntaxText(a)
	if strings.Contains(text, "MAC address") {
		return nil
	}
	v4 := strings.Contains(text, "A.B.C.D") || strings.Contains(text, "IPv4")
	v6 := strings.Contains(text, "IPv6")
	if strings.Contains(text, undocumented) && (v4 || reAddressArg.MatchString(arg)) {
		v4, v6 = true, true
	}
	var out []string
	if v4 {
		out = append(out, addressesV4...)
	}
	if v6 {
		out = append(out, addressesV6...)
	}
	if strings.Contains(text, "%Interface") {
		out = append(out, addressesZone...)
	}
	if len(out) > 0 {
		out = append(out, addressName)
	}
	return out
}

// onlyAddresses tells whether the syntax has nothing else, such as a range or an interface.
func onlyAddresses(a argSyntax) bool {
	for _, n := range a.Syntax {
		if regexp.MustCompile(`string value|[Rr]ange|Interface|none`).MatchString(n.Text) {
			return false
		}
	}
	return true
}

// addresses asks each argument of a menu on its own: with two in one item RouterOS names
// only the first that it refuses. The items are those of the probe. A menu with settings
// is not asked: the router can go by the address at once (the watchdog restarts it when
// the address does not answer).
func (p *prober) addresses(ctx context.Context, path string, dump syntaxDump) map[string]addressAnswers {
	questions, out := map[string][]string{}, map[string]addressAnswers{}
	for _, arg := range dump.args(path) {
		a, _ := dump.get(path, arg)
		if q := addressQuestions(arg, a); len(q) > 0 && !hardwareSkip(path, arg) && !skipArg(path, arg) && p.leaveAlone[path+" "+arg] == "" {
			questions[arg] = q
		}
	}
	if len(questions) == 0 {
		return out
	}
	none := func(why string) map[string]addressAnswers {
		for arg := range questions {
			out[path+" "+arg] = addressAnswers{why: why}
		}
		return out
	}
	if !clearsIn(path) {
		return none("the menu is behind a guard")
	}
	if m, ok := p.menus[path]; ok && (!m.has("set") || !m.has("add")) {
		return none("the menu has no add and set for an item of the probe")
	}
	setup := p.setupOf(path, true)
	added := []string{}
	defer func() { p.cleanup(context.WithoutCancel(ctx), &probeTarget{setup: added}) }()
	for _, it := range setup.Needs {
		id, err := p.addItem(withSetup(ctx), probeItem{it.Menu, it.Set})
		if err != nil {
			return none("setup " + it.Menu + ": " + routerMessage(err))
		}
		added = append(added, it.Menu+" "+id)
	}
	least, err := p.addLeast(ctx, path, dump, setup.Set)
	if err != nil {
		return none("no item for it: " + routerMessage(err))
	}
	p.remove(context.WithoutCancel(ctx), path, least.id)
	for _, arg := range slices.Sorted(maps.Keys(questions)) {
		if ctx.Err() != nil {
			break
		}
		out[path+" "+arg] = p.askAddress(ctx, path, arg, questions[arg], least.args)
	}
	return out
}

func (p *prober) askAddress(ctx context.Context, path, arg string, questions []string, args map[string]string) addressAnswers {
	id, err := p.addItem(ctx, probeItem{path, args})
	if err != nil {
		return addressAnswers{why: "no item for it: " + routerMessage(err)}
	}
	t := &probeTarget{path: path, id: id, created: true}
	defer func() { p.remove(context.WithoutCancel(ctx), path, t.id) }() // set can give it another id
	line, _ := samplesFor(p.samples, path, arg)
	with := map[string]string{}
	for _, kv := range line.with {
		if kv[0] != arg {
			with[kv[0]] = kv[1]
		}
	}
	if len(with) > 0 {
		if err := p.setAll(ctx, t, with); err != nil {
			return addressAnswers{why: "what it needs first is refused: " + routerMessage(err)}
		}
	}
	same := func(now, v string) bool { // the network is enough
		return slices.ContainsFunc(routeros.AddressComparisons(), func(r routeros.AddressRule) bool { return r.Equal(now, v) })
	}
	shown, taken := map[string]string{}, false
	for _, v := range questions {
		if err := p.set(ctx, t, arg, v); err != nil {
			if ofGuard(err) || lostConnection(err) {
				return addressAnswers{why: routerMessage(err)}
			}
			shown[v] = addressRefused
			continue
		}
		now, err := p.value(ctx, t, arg)
		switch {
		case err != nil:
			return addressAnswers{why: routerMessage(err)}
		case now == "":
			return addressAnswers{why: v + " written, and nothing shows it"}
		case !same(now, v):
			return addressAnswers{why: v + " written, and RouterOS shows " + now}
		}
		shown[v], taken = now, taken || v != addressName
	}
	if !taken {
		return addressAnswers{why: "RouterOS took none of the addresses"}
	}
	return addressAnswers{shown: shown}
}

func (a addressAnswers) line(key string) string {
	if len(a.shown) == 0 {
		return key + " unknown # " + strings.Join(strings.Fields(a.why), " ")
	}
	for _, v := range addressesAsked() {
		if a.shown[v] != "" {
			key += " " + v + "=" + escapeValues([]string{a.shown[v]})
		}
	}
	return key
}

func writeAddresses(file, version string, addresses map[string]addressAnswers) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# What RouterOS %s shows after each way to write an address, as the probe measured it on items\n", version)
	b.WriteString("# of its own (go run ./tools/schema_changes -list-probe): written=shown, or refused.\n")
	for _, k := range slices.Sorted(maps.Keys(addresses)) {
		b.WriteString(addresses[k].line(k) + "\n")
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// loadAddresses reads a file; without one there is nothing.
func loadAddresses(file string) (map[string]addressAnswers, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]addressAnswers{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]addressAnswers{}
	for i, line := range strings.Split(string(b), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line, why, _ := strings.Cut(line, " # ")
		f := strings.Fields(line)
		if len(f) < 3 {
			return nil, fmt.Errorf(`%s:%d: want "path argument written=shown..." or "path argument unknown # why"`, file, i+1)
		}
		a := addressAnswers{shown: map[string]string{}, why: why}
		for _, pair := range f[2:] {
			v, shown, ok := strings.Cut(pair, "=")
			if pair == "unknown" && len(f) == 3 {
				continue
			}
			if !ok || shown == "" || !slices.Contains(addressesAsked(), v) {
				return nil, fmt.Errorf("%s:%d: %s: no question of the probe with an answer", file, i+1, pair)
			}
			a.shown[v] = unescapeValues(shown)[0]
		}
		out[f[0]+" "+f[1]] = a
	}
	return out, nil
}

// loadAddressDumps reads addresses/, by release.
func loadAddressDumps(dir string) (map[string]map[string]addressAnswers, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]addressAnswers{}
	for _, file := range files {
		if out[strings.TrimSuffix(filepath.Base(file), ".txt")], err = loadAddresses(file); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// addressesOf joins the answers of the releases, which have to be the same.
func (f *facts) addressesOf(menu, arg string) (map[string]string, error) {
	out := map[string]string{}
	why := "it was not measured (-list-probe -menu " + menu + ")"
	for _, v := range slices.Sorted(maps.Keys(f.addresses)) {
		a, ok := f.addresses[v][menu+" "+arg]
		if ok && len(a.shown) == 0 {
			why = a.why
		}
		for asked, shown := range a.shown {
			if was := out[asked]; was != "" && was != shown {
				return nil, fmt.Errorf("RouterOS %s makes %s of %s, and another release %s", v, shown, asked, was)
			}
			out[asked] = shown
		}
	}
	if len(out) == 0 {
		return nil, errors.New(why)
	}
	return out, nil
}

// refusalsCount tells whether a refused address says what the argument takes: it takes only addresses, and no names.
func refusalsCount(answers map[string]string, only bool) bool {
	name := answers[addressName]
	return only && (name == "" || name == addressRefused)
}

// addressRules chooses the comparison and the check of an argument by what RouterOS did
// with the addresses. check is what the syntax alone gives. Where it takes other values,
// too, a refusal says nothing about those, and check stays.
func addressRules(answers map[string]string, check string, only bool) (compare, validate string, err error) {
	only = refusalsCount(answers, only)
	answers = maps.Clone(answers)
	delete(answers, addressName)
	var taken, refused []string
	for _, v := range slices.Sorted(maps.Keys(answers)) {
		if answers[v] == addressRefused {
			refused = append(refused, v)
		} else {
			taken = append(taken, v)
		}
	}
	fits := func(r routeros.AddressRule) bool {
		for _, a := range taken {
			for _, b := range taken { // b in the configuration, and what a became on the router
				if r.Equal(answers[a], b) != (answers[a] == answers[b]) {
					return false
				}
			}
		}
		return true
	}
	comparisons := routeros.AddressComparisons()
	i := slices.IndexFunc(comparisons, fits)
	if i < 0 {
		return "", "", fmt.Errorf("DiffSuppressFunc: RouterOS shows %s, and no comparison knows that: one in own", shownAs(answers, taken))
	}
	if !only {
		return comparisons[i].Go, check, nil
	}
	checks := routeros.AddressChecks()
	right := func(r routeros.AddressRule) bool {
		return !slices.ContainsFunc(taken, func(v string) bool { return !r.Takes(v) }) && !slices.ContainsFunc(refused, r.Takes)
	}
	j := slices.IndexFunc(checks, func(r routeros.AddressRule) bool { return r.Go == check && right(r) })
	if j < 0 {
		j = slices.IndexFunc(checks, right)
	}
	if j < 0 {
		return "", "", fmt.Errorf("ValidateFunc: RouterOS refuses %s and takes %s, and no check does the same: one in own",
			strings.Join(refused, ", "), strings.Join(taken, ", "))
	}
	return comparisons[i].Go, checks[j].Go, nil
}

func shownAs(answers map[string]string, taken []string) string {
	var out []string
	for _, v := range taken {
		out = append(out, answers[v]+" for "+v)
	}
	return strings.Join(out, ", ")
}
