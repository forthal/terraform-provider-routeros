package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// ownWith is an own part as it was in the repository, with other lines.
func ownWith(t *testing.T, name string, pairs ...string) *ownPart {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "reads", name+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for i := 0; i < len(pairs); i += 2 {
		if strings.Count(text, pairs[i]) != 1 {
			t.Fatalf("%s: not once: %q", name, pairs[i])
		}
		text = strings.Replace(text, pairs[i], pairs[i+1], 1)
	}
	own, err := readOwnPart(name, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return own
}

func measuredReads(key string, shown map[string]string) map[string]map[string]readAnswers {
	return map[string]map[string]readAnswers{"7.25.3": {key: {shown: shown}}}
}

// said checks what the generator says: want in the error, "" for no error.
func said(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
		t.Errorf("want %q, got %v", want, err)
	}
}

// A value that RouterOS reads back as another one needs a comparison, or a reason.
func TestGenerateReads(t *testing.T) {
	const (
		relay    = "routeros_ipv6_dhcp_relay"
		delay    = "  delay_threshold:\n    description: >-\n"
		interfac = "  interface:\n    list: false\n"
		link     = "  link_address:\n    list: false\n"
		compare  = "    own: [{kind: own, set: DiffSuppressFunc, to: noneIsZero, why: A test.}]\n"
		check    = "    own: [{kind: own, set: ValidateFunc, to: noZero, why: A test.}]\n"
		reason   = "    reads: {\"0\": A test.}\n"
		none     = "/ipv6/dhcp-relay delay-threshold"
	)
	of := func(name, more string) []string {
		return []string{name, strings.Replace(name, ":\n", ":\n"+more, 1)}
	}
	for name, tt := range map[string]struct {
		key   string
		shown map[string]string
		pairs []string
		want  string
	}{
		"as written":                   {key: none, shown: map[string]string{"5": "5s", "60s": "1m", "none": "none"}},
		"otherwise":                    {key: none, shown: map[string]string{"0": "none"}, want: "gap: delay_threshold: DiffSuppressFunc: RouterOS reads 0 back as none"},
		"otherwise, compared":          {key: none, shown: map[string]string{"0": "none"}, pairs: of(delay, compare)},
		"otherwise, a reason":          {key: none, shown: map[string]string{"0": "none"}, pairs: of(delay, check+reason)},
		"otherwise, no reason":         {key: none, shown: map[string]string{"0": "none"}, pairs: of(delay, check), want: "reads 0 back as none"},
		"a reason for nothing":         {key: none, shown: map[string]string{"5": "5s"}, pairs: of(delay, reason), want: `delay_threshold: reads: "0" makes no change`},
		"gone":                         {key: none, shown: map[string]string{"0": readAbsent}, want: "gap: delay_threshold: reads: RouterOS takes 0, and shows no value then"},
		"gone, a comparison":           {key: none, shown: map[string]string{"0": readAbsent}, pairs: of(delay, compare), want: "RouterOS takes 0, and shows no value then"},
		"gone, a comparison, a reason": {key: none, shown: map[string]string{"0": readAbsent}, pairs: of(delay, compare+reason)},
		"a flag that goes":             {key: "/ipv6/dhcp-relay store-relayed-bindings", shown: map[string]string{"no": readAbsent, "yes": "true"}},
		"a flag that is not taken":     {key: "/ipv6/dhcp-relay store-relayed-bindings", shown: map[string]string{"yes": "no"}, want: "gap: store_relayed_bindings: DiffSuppressFunc: RouterOS reads yes back as no"},
		"no name of an interface":      {key: "/ipv6/dhcp-relay interface", shown: map[string]string{"0": "none", "0.0.0.0": "x", "ether1": "ether1"}},
		"only what clears it":          {key: none, shown: map[string]string{"auto": "none"}, want: "gap: delay_threshold: reads: nobody has read back what somebody wrote to it: the probe has only the values that it tried in order to clear it"},
		"another name":                 {key: "/ipv6/dhcp-relay interface", shown: map[string]string{"ether1": "ether1 (up)"}, want: "gap: interface: DiffSuppressFunc: RouterOS reads ether1 back as ether1 (up)"},
	} {
		t.Run(name, func(t *testing.T) {
			f := testFacts(t)
			f.reads = restRead(t, f, measuredReads(tt.key, tt.shown))
			_, err := f.generate(ownWith(t, relay, tt.pairs...))
			said(t, err, tt.want)
		})
	}

	// The list probe has the reads of its samples, too.
	f := testFacts(t)
	f.probes["7.25.3"].Args[none] = argBehavior{Obs: obsSingle, Values: []string{"5s", "10s"}, Read: []string{"5s", "none"}}
	_, err := f.generate(ownWith(t, relay))
	said(t, err, "RouterOS reads 10s back as none")
	// Without another form they came back as they were written, which is an answer, too. A value that
	// print leaves out is one, and no verdict is none.
	for _, tt := range []struct {
		b    argBehavior
		want string
	}{
		{argBehavior{Obs: obsSingle, Values: []string{"5s", "10s"}}, ""},
		{argBehavior{Obs: obsSingle, Values: []string{"5s", "10s"}, Hidden: true}, "gap: delay_threshold: reads: RouterOS takes 5s, and shows no value then"},
		{argBehavior{Obs: obsSingle, Values: []string{"5s", "10s"}, Ignored: true}, "nobody has read back what somebody wrote to it"},
		{argBehavior{Obs: obsUnknown, Values: []string{"5s", "10s"}, Why: "refused"}, "nobody has read back what somebody wrote to it"},
	} {
		f.reads = restRead(t, f, nil)
		delete(f.reads["the rest"], none)
		f.probes["7.25.3"].Args[none] = tt.b
		_, err = f.generate(ownWith(t, relay))
		said(t, err, tt.want)
		// Nobody can read back what RouterOS never shows. A reason why nobody did is idle then.
		never := "not_shown: {delay_threshold: A test.}\nattributes:\n"
		_, err = f.generate(ownWith(t, relay, "attributes:\n", never))
		said(t, err, "")
		_, err = f.generate(ownWith(t, relay, append(of(delay, "    reads: {\"?\": A test.}\n"), "attributes:\n", never)...))
		said(t, err, `delay_threshold: reads: "?" makes no change`)
	}
	// A resource that was there before stays as it is.
	f.reads = restRead(t, f, measuredReads("/ip/pool name", map[string]string{"t012a": "T012A"}))
	f.cleared["7.25.3"]["/ip/pool next-pool"] = clearBehavior{Obs: clearDone, Ways: []string{"none"}, Value: "t012-extra1"}
	_, err = f.generate(ownWith(t, "routeros_ip_pool"))
	said(t, err, "")

	// The answers about addresses decide how one is written, and nothing about a word.
	raw := "/ipv6/firewall/raw src-address"
	f = testFacts(t)
	f.reads = restRead(t, f, measuredReads(raw, map[string]string{"2001:db8::1": "2001:db8::1/128"}))
	_, err = f.generate(ownWith(t, "routeros_ipv6_firewall_raw"))
	said(t, err, "")
	f.reads = restRead(t, f, measuredReads(raw, map[string]string{"2001:db8::77/64": "2001:db8::/64"}))
	_, err = f.generate(ownWith(t, "routeros_ipv6_firewall_raw"))
	said(t, err, "")
	f.reads = restRead(t, f, measuredReads(raw, map[string]string{"::": "auto"}))
	_, err = f.generate(ownWith(t, "routeros_ipv6_firewall_raw"))
	said(t, err, "RouterOS reads :: back as auto")

	// [!]Type[:Code]: the type alone is a value, too. The words are for clearing it.
	for written, want := range map[string]string{"0": "RouterOS reads 0 back as 0:0, with :0 added", "128": "RouterOS reads 128 back as 128:0, with :0 added", "auto": "", "no": ""} {
		f.reads = restRead(t, f, measuredReads("/ipv6/firewall/raw icmp-options", map[string]string{written: written + ":0", "129:0": "129:0"}))
		_, err = f.generate(ownWith(t, "routeros_ipv6_firewall_raw"))
		said(t, err, want)
	}
	// So is a word alone, and a comparison by hand is no answer to what the added part means.
	f.reads = restRead(t, f, measuredReads("/ipv6/firewall/raw headers", map[string]string{"none": "none:exact"}))
	_, err = f.generate(ownWith(t, "routeros_ipv6_firewall_raw"))
	said(t, err, "gap: headers: reads: RouterOS reads none back as none:exact, with :exact added, and nobody has asked a new item")
	f.reads = restRead(t, f, measuredReads("/ipv6/firewall/raw headers", map[string]string{"hop:exact": "exact:hop"}))
	_, err = f.generate(ownWith(t, "routeros_ipv6_firewall_raw"))
	said(t, err, "")
}

// Nobody says what a part means that RouterOS added before a new item was asked for it, also not in reads.
func TestGenerateAddedPart(t *testing.T) {
	const key, icmp = "/ipv6/firewall/raw icmp-options", "  icmp_options:\n    list: false\n"
	f := testFacts(t)
	generate := func(reason string, fresh ...string) error {
		f.reads = restRead(t, f, measuredReads(key, map[string]string{"0": "0:0"}))
		for i, shown := range fresh { // each on a release
			f.reads[strconv.Itoa(i)] = map[string]readAnswers{key: {fresh: map[string]string{"0": shown}}}
		}
		_, err := f.generate(ownWith(t, "routeros_ipv6_firewall_raw", icmp, icmp+reason))
		return err
	}
	const why = "    reads: {\"0\": A test.}\n"
	defer func(old map[string]string) { askLater = old }(askLater)
	askLater = map[string]string{key: "A test."}
	said(t, generate(why), "")
	askLater = nil
	const ask = "with :0 added, and nobody has asked a new item"
	said(t, generate(""), ask)
	said(t, generate(why), ask)
	for _, tt := range []struct {
		fresh []string
		want  string
	}{
		{[]string{"0"}, "A new item keeps 0 as it is, so the part is of the value before"},
		{[]string{"0", "0"}, "A new item keeps 0 as it is, so the part is of the value before"},
		{[]string{"0:0"}, "with :0 added, also on a new item. What does the value mean without it?"},
		{[]string{"0", "0:0"}, "A new item shows 0 or 0:0. What"},
	} {
		said(t, generate("", tt.fresh...), tt.want)
		said(t, generate(why, tt.fresh...), "")
	}
	// A menu without add has no new item to ask.
	if f.takesItems("/queue/interface") || !f.takesItems("/ipv6/firewall/raw") {
		t.Error("the menus with add")
	}
}

// An entry of askLater goes with the answer.
func TestAskLater(t *testing.T) {
	reads, err := loadReadDumps("reads")
	if err != nil {
		t.Fatal(err)
	}
	for key := range askLater {
		waits := false
		for v, answers := range reads {
			a, ok := answers[key]
			for written, shown := range a.shown {
				waits = waits || (wroteRead{written, shown}).added() != ""
			}
			if len(a.fresh) > 0 {
				t.Errorf("%s: asked on %s: take it out of askLater", key, v)
			}
			if !ok {
				t.Errorf("%s: not in the reads of %s", key, v)
			}
		}
		if !waits {
			t.Errorf("%s: RouterOS adds no part: take it out of askLater", key)
		}
	}
}

// A setting that a write of another one changes needs a word about what the resource does.
func TestGenerateChangedBy(t *testing.T) {
	const key, relay, delay = "/ipv6/dhcp-relay delay-threshold", "routeros_ipv6_dhcp_relay", "  delay_threshold:\n    description: >-\n"
	const why = "    reads: {\"by@*\": A test.}\n"
	f := testFacts(t)
	by := func(m map[string]string) {
		a := readAnswers{shown: map[string]string{"5s": "5s"}, by: m}
		f.reads = restRead(t, f, map[string]map[string]readAnswers{"7.24.8": {key: a}, "7.25.3": {key: a}})
	}
	generate := func(text string) error {
		_, err := f.generate(ownWith(t, relay, delay, strings.Replace(delay, "\n", "\n"+text, 1)))
		return err
	}
	by(map[string]string{"port": readAbsent, "channel": "5s"})
	said(t, generate(""), "gap: delay_threshold: reads: RouterOS changes this when another setting is written without it: channel (then 5s), port (then (absent)).")
	said(t, generate(why), "")
	by(map[string]string{byAny: goneName})
	said(t, generate(""), "")
	said(t, generate(why), `reads: "by@*" makes no change in the plan`)
}

// A setting that nobody has asked about does not look like one that keeps its value.
func TestGenerateNotAsked(t *testing.T) {
	const (
		menu, nd     = "/ipv6/nd/settings", "routeros_ipv6_nd_settings"
		ignored      = "  router_advertisement_ignored_options:\n"
		distance     = "  router_advertisement_route_distance:\n"
		why          = "    reads: {\"by@?\": A test.}\n"
		whyIgnored   = ignored + why
		nobody       = "nobody has asked whether a write of another setting changes this one, or a write of this one another: "
		notAskedText = "gap: router_advertisement_ignored_options: reads: " + nobody
	)
	defer func(old map[string]string) { askOthersLater = old }(askOthersLater)
	askOthersLater = map[string]string{menu: "A test."}
	f := testFacts(t)
	kept := map[string]string{byAny: goneName}
	reads := func(ignored, distance map[string]string) map[string]readAnswers {
		return map[string]readAnswers{menu + " router-advertisement-ignored-options": {shown: map[string]string{"mtu": "mtu"}, by: ignored},
			menu + " router-advertisement-route-distance": {shown: map[string]string{"5": "5"}, by: distance}}
	}
	generate := func(pairs ...string) error {
		_, err := f.generate(ownWith(t, nd, pairs...))
		return err
	}
	not := map[string]string{byNot: "no sample"}

	f.reads = map[string]map[string]readAnswers{"7.25.3": reads(not, kept)}
	said(t, generate(), "")
	askOthersLater = nil
	said(t, generate(), notAskedText+"no sample. It protects the router")
	said(t, generate(ignored, whyIgnored), "")
	said(t, generate(ignored, whyIgnored, distance, distance+why), `router_advertisement_route_distance: reads: "by@?" makes no change in the plan`)
	// The files of a probe that did not say what it had left out.
	f.reads = map[string]map[string]readAnswers{"7.25.3": reads(nil, kept)}
	said(t, generate(), notAskedText+"the probe says nothing about it")
	f.reads = map[string]map[string]readAnswers{"7.25.3": {menu + " router-advertisement-route-distance": {by: kept}}}
	said(t, generate(), notAskedText+"the probe says nothing about it")
	// Also of an attribute that resources share.
	const use, value = "    description: Distance of the default route from router advertisements.\n", "    use: PropDscpRw\n"
	f.reads = map[string]map[string]readAnswers{"7.25.3": reads(kept, not)}
	said(t, generate(use, value), "gap: router_advertisement_route_distance: reads: "+nobody+"no sample")
	said(t, generate(use, value+why), "")
	said(t, generate(use, value+strings.Replace(why, "by@?", "1", 1)), "with use only for by@")
	// One release with an answer is enough, and what changes it is still there.
	f.reads = map[string]map[string]readAnswers{"7.24.8": reads(kept, kept), "7.25.3": reads(not, kept)}
	said(t, generate(), "")
	f.reads = map[string]map[string]readAnswers{"7.25.3": reads(map[string]string{byNot: "one sample", "router-advertisement-route-distance": readAbsent}, kept)}
	said(t, generate(), "RouterOS changes this when another setting is written without it: router-advertisement-route-distance (then (absent)).")
	said(t, generate(), notAskedText+"one sample")
	// Nobody has measured the menu.
	f.reads = map[string]map[string]readAnswers{}
	said(t, generate(), notAskedText+noAnswer)
	// An item has no such question.
	f.reads = restRead(t, f, map[string]map[string]readAnswers{"7.25.3": {"/ipv6/dhcp-relay delay-threshold": {shown: map[string]string{"5": "5s"}}}})
	_, err := f.generate(ownWith(t, "routeros_ipv6_dhcp_relay"))
	said(t, err, "")
}

// An entry of askOthersLater goes with the answer.
func TestAskOthersLater(t *testing.T) {
	reads, err := loadReadDumps("reads")
	if err != nil {
		t.Fatal(err)
	}
	for menu := range askOthersLater {
		measured := false
		for v, answers := range reads {
			for key, a := range answers {
				if !strings.HasPrefix(key, menu+" ") {
					continue
				}
				if measured = true; len(a.by) > 0 {
					t.Errorf("%s: asked on %s: take %s out of askOthersLater", key, v, menu)
				}
			}
		}
		if !measured {
			t.Errorf("%s: nobody has measured it: take it out of askOthersLater", menu)
		}
	}
}

func TestAddedPart(t *testing.T) {
	for r, want := range map[wroteRead]string{
		{"0", "0:0"}: ":0", {"!8", "!8:0"}: ":0", {"none", "none:exact"}: ":exact", {"10s", "10s,10"}: ",10", {"192.0.2.1", "192.0.2.1/32"}: "/32",
		{"5", "5s"}: "", {"60s", "1m"}: "", {"0", "none"}: "", {"0x809b", "0x809B"}: "", {"a", "a"}: "", {"", ":0"}: "", {"0", readAbsent}: "", {"ether1", "ether1 (up)"}: "",
	} {
		if got := r.added(); got != want {
			t.Errorf("%s: added %q, want %q", r, got, want)
		}
	}
}

func TestFirstPart(t *testing.T) {
	number := []syntaxNode{{Nested: 1, Kind: "d", Symbol: "Type", Text: "Num"}, {Nested: 2, Kind: "d", Symbol: "Num", Text: "0..255    (integer number)"},
		{Nested: 1, Kind: "d", Symbol: "Code", Text: "Start[-End]"}, {Nested: 2, Kind: "d", Symbol: "Start", Text: "0..7"}}
	for text, want := range map[string]bool{"[!]Type[:Code]": true, "Type[:Code]": true, "Type[:Code][,Other]": true,
		"Type:Code": false, "[!]Type": false, "Type": false, "Code[:Type]": false, "Other[:Code]": false, "": false} {
		got := firstPart(argSyntax{Syntax: append([]syntaxNode{{Symbol: "IcmpOptions", Kind: "d", Text: text}}, number...)}).Ints
		if want != (len(got) == 1 && got[0] == intRange{0, 255}) || !want && len(got) > 0 {
			t.Errorf("%q: %v, want the numbers of the type: %v", text, got, want)
		}
	}
	if got := firstPart(argSyntax{}); len(got.Ints) > 0 {
		t.Errorf("without a syntax: %v", got)
	}
}

// With a comparison by hand the test writes such a value.
func TestGenerateReadsTested(t *testing.T) {
	const (
		delay   = "  delay_threshold:\n    description: >-\n"
		own     = "  delay_threshold:\n    own: [{kind: own, set: DiffSuppressFunc, to: noneIsZero, why: A test.}]\n    description: >-\n"
		values  = "    delay_threshold: [5s, 10s]\n"
		spelled = "  spelled: {delay_threshold: {as: \"0\", why: A test.}}\n  values:\n"
	)
	for _, tt := range []struct {
		values, spelled, want string
	}{
		{"[none, 5s]", "  values:\n", "gap: test.spelled: delay_threshold: RouterOS reads 0 back as none"},
		{"[none, 5s]", spelled, ""},
		{`["0", 5s]`, spelled, "test.values: delay_threshold: RouterOS reads 0 back as none"},
	} {
		f := testFacts(t)
		f.reads = restRead(t, f, measuredReads("/ipv6/dhcp-relay delay-threshold", map[string]string{"0": "none"}))
		g, err := f.generate(ownWith(t, "routeros_ipv6_dhcp_relay", delay, own, values, "    delay_threshold: "+tt.values+"\n", "  values:\n", tt.spelled))
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.testData(g)
		said(t, err, tt.want)
	}
}

// What a new item has as *0 is required, and the probe has to add one with it.
func TestGenerateNamesNothing(t *testing.T) {
	const setup = "  other: {dhcp-options: t012-extra2}\n"
	f := testFacts(t)
	m := f.probes["7.25.3"].Menus["/ipv6/dhcp-relay"]
	m.Values = maps.Clone(m.Values)
	if m.Values == nil {
		m.Values = map[string]freshValue{}
	}
	m.Values["link-address"] = freshValue{Value: "*0"}
	f.probes["7.25.3"].Menus["/ipv6/dhcp-relay"] = m
	_, err := f.generate(ownWith(t, "routeros_ipv6_dhcp_relay"))
	said(t, err, "gap: setup: set: a value of link-address: a new item without it has *0 there")
	g, err := f.generate(ownWith(t, "routeros_ipv6_dhcp_relay", setup, setup+"  set: {link-address: \"2001:db8::1\"}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if a, _ := g.attribute("link_address"); !a.required() {
		t.Errorf("link_address is not required: %+v", a.fields)
	}
}

// What RouterOS does with an item that is gone, the probe says, and no person.
func TestGenerateUsedMeasured(t *testing.T) {
	const (
		byHand = "in_use:\n  queue: >-\n    RouterOS deletes a queue type in use, and the interface shows its number, *8 (7.24.8, 7.25.3 and 7.26rc4,\n" +
			"    TestAccQueueInterfaceTypeInUse). The description says what to do.\n"
		literal = `queue     = "ethernet-default"`
		refers  = `queue     = routeros_queue_type.fast.name`
		comment = "# Before you remove what queue refers to, write another value here and apply that.\nresource \"routeros_queue_interface\""
	)
	gone := func(answers ...string) map[string]map[string]readAnswers {
		out := map[string]map[string]readAnswers{}
		for i, a := range answers {
			out[[]string{"7.24.8", "7.25.3"}[i]] = map[string]readAnswers{"/queue/interface queue": {gone: map[string]string{"/queue/type": a}}}
		}
		return out
	}
	f := testFacts(t)
	f.cleared["7.25.3"]["/queue/interface queue"] = clearBehavior{Obs: clearDone, Ways: []string{"only-hardware-queue"}, Value: "default-small"}
	_, err := f.generate(ownWith(t, "routeros_queue_interface"))
	said(t, err, "")
	_, err = f.generate(ownWith(t, "routeros_queue_interface", byHand, ""))
	said(t, err, "put such an item into needs of setup")
	f.reads = restRead(t, f, map[string]map[string]readAnswers{"7.25.3": {"/queue/interface queue": {why: noUseOf + "setup /queue/type: no"}}})
	_, err = f.generate(ownWith(t, "routeros_queue_interface", byHand, ""))
	said(t, err, "(the probe: setup /queue/type: no)")
	f.reads = restRead(t, f, map[string]map[string]readAnswers{"7.25.3": {"/queue/interface queue": {why: "refused; " + noUseOf + "setup /queue/type: no"}}})
	_, err = f.generate(ownWith(t, "routeros_queue_interface", byHand, ""))
	said(t, err, "(the probe: setup /queue/type: no)")
	f.reads = restRead(t, f, gone(goneNumber))
	_, err = f.generate(ownWith(t, "routeros_queue_interface"))
	said(t, err, "in_use: the probe has measured queue: leave it out")
	f.reads = restRead(t, f, gone(goneNumber, goneNo))
	_, err = f.generate(ownWith(t, "routeros_queue_interface", byHand, ""))
	said(t, err, "RouterOS 7.25.3: (not removed) after the removal of an item of /queue/type, and (number)")
	_, err = f.generate(ownWith(t, "routeros_queue_interface"))
	said(t, err, "") // A person has decided.

	for answer, tt := range map[string]struct {
		text  string
		first bool // another value has to come first
	}{
		goneNumber:       {"this then names nothing: write another value", true},
		goneName:         {"its name stays: write another value", true},
		goneNo:           {"RouterOS refuses to remove an item of `/queue/type` that is in use here: write another value", true},
		goneItem:         {"RouterOS removes this one, too.", false},
		readAbsent:       {"RouterOS leaves no value here.", false},
		"ethernet-small": {"RouterOS writes `ethernet-small` here.", false},
	} {
		f.reads = restRead(t, f, gone(answer, answer))
		for _, value := range []string{literal, refers} {
			g, err := f.generate(ownWith(t, "routeros_queue_interface", byHand, "", literal, value))
			if err != nil {
				t.Fatal(err)
			}
			src, err := g.source()
			src = regexp.MustCompile(`" \+\n\s*"`).ReplaceAll(src, nil)
			if err != nil || !strings.Contains(string(src), tt.text) {
				t.Errorf("%s: %v, want %q in\n%s", answer, err, tt.text, src)
			}
			if got := strings.Contains(g.example(), comment); got != (tt.first && value == refers) {
				t.Errorf("%s, %s: the example is\n%s", answer, value, g.example())
			}
		}
	}
}

// The check of the resources that are there knows the reads, too.
func TestReadProblems(t *testing.T) {
	str := &schema.Schema{Type: schema.TypeString, Optional: true}
	narrow := &schema.Schema{Type: schema.TypeString, Optional: true, ValidateFunc: validation.StringInSlice([]string{"none"}, false)}
	timed := &schema.Schema{Type: schema.TypeString, Optional: true, DiffSuppressFunc: routeros.TimeEqual}
	number := &schema.Schema{Type: schema.TypeInt, Optional: true, ValidateFunc: validation.IntBetween(0, 9)}
	flag := &schema.Schema{Type: schema.TypeBool, Optional: true}
	for _, tt := range []struct {
		attr           *schema.Schema
		written, shown string
		want           string
	}{
		{str, "0", "none", "0 > none"},
		{str, "0", "0", ""},
		{str, "0", readAbsent, ""}, // clearUnsetFields and the read know it
		{narrow, "0", "none", ""},  // the plan refuses it
		{timed, "60s", "1m", ""},
		{timed, "0", "none", "0 > none"},
		{number, "0", "25", "0 > 25"},
		{number, "0", "0", ""},
		{number, "10", "25", ""}, // the plan refuses it
		{flag, "yes", "true", ""},
		{flag, "yes", "no", "yes > no"},
	} {
		res := testResource(map[string]*schema.Schema{"x": tt.attr})
		var got []string
		for _, p := range behaviorProblems(res, "x", tt.attr, argBehavior{Obs: obsSingle, After: []wroteRead{{tt.written, tt.shown}}}) {
			got = append(got, p.Kind+":"+p.Detail)
		}
		want := ""
		if tt.want != "" {
			want = "normalised:" + tt.want
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s > %s: got %q, want %q", tt.written, tt.shown, got, want)
		}
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "reads"), 0o755); err != nil {
		t.Fatal(err)
	}
	for file, text := range map[string]string{"samples.txt": "", "reads/1.txt": "/m delay 0=none abc=none 5=5s\n/m new unknown # no\n/other x a=b\n"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lists := map[string]probeDump{"1": {Args: map[string]argBehavior{"/m delay": {Obs: obsSingle}}}}
	dumps := map[string]syntaxDump{"1": {"/m delay": argSyntax{Syntax: []syntaxNode{{Kind: "e", Symbol: "Delay", Text: "time interval"}}}}}
	if err := addReads(lists, dumps, dir); err != nil {
		t.Fatal(err)
	}
	// abc is no time: the probe tried it to find what clears the argument.
	if a := lists["1"].Args["/m delay"]; len(lists["1"].Args) != 1 || a.Obs != obsSingle || len(a.After) != 2 || a.After[0] != (wroteRead{"0", "none"}) {
		t.Errorf("%+v", lists["1"].Args)
	}
}

// Words that are open can be the name of an item, too: /user/aaa default-group takes any group.
func TestGenerateInUseOpenWords(t *testing.T) {
	const asked = "gap: in_use: default_group seems to name an item"
	for _, tt := range []struct {
		words    string
		existing bool
		want     bool
	}{{"open", false, true}, {"closed", false, false}, {"open", true, false}} {
		own := &ownPart{Resource: "routeros_test", Menu: "/user/aaa", Existing: tt.existing, Attributes: map[string]ownAttribute{
			"default_group": {Description: "A test.", Words: tt.words}, "accounting": {Description: "A test.", Words: tt.words}}}
		_, err := testFacts(t).generate(own)
		if err == nil || strings.Contains(err.Error(), asked) != tt.want || strings.Contains(err.Error(), "in_use: accounting") {
			t.Errorf("words %s, existing %t: asked %t, got %v", tt.words, tt.existing, tt.want, err)
		}
	}
}

// Next to a range of numbers the words are not all: a choice of them would refuse each number.
func TestGenerateWordsAndNumbers(t *testing.T) {
	f := testFacts(t)
	list := false
	for words, want := range map[string]string{
		"":       "gap: code: words: open: it takes the numbers 1..254, too, next to client-id, ",
		"closed": "code: words: not closed: it takes the numbers 1..254, too, next to client-id, ",
		"open":   "",
	} {
		own := &ownPart{Resource: "routeros_test", Menu: "/ip/dhcp-client/option", Attributes: map[string]ownAttribute{
			"code": {Description: "A test.", List: &list, Words: words}}, Removal: map[string][]string{"unknown": {"code"}}}
		info, _ := f.info(own.Menu)
		a, err := f.argument(own, info, "code", "code", "", true)
		if want != "" {
			said(t, err, want)
		} else if err != nil && strings.Contains(err.Error(), "words:") {
			t.Error(err)
		}
		for _, field := range a.fields {
			if strings.Contains(field.value, "StringInSlice") {
				t.Errorf("words %q: %s", words, field.value)
			}
		}
	}
}
