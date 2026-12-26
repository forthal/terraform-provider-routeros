package main

import (
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// Each answer of the probe has three states: it was measured, it was not and the file says
// why, or the file has no word about it. Only the first one passes without a person, and the
// last one never looks like it. A new kind of answer needs an entry here.
func TestEveryAnswerHasThreeStates(t *testing.T) {
	const (
		relay, raw, queue, nd = "routeros_ipv6_dhcp_relay", "routeros_ipv6_firewall_raw", "routeros_queue_interface", "routeros_ipv6_nd_settings"

		relayMenu = "/ipv6/dhcp-relay"
		reason    = "a reason of the probe"
		delay     = "  delay_threshold:\n"
		link      = "  link_address:\n    list: false\n"
		options   = "  dhcp_options:\n    list: true\n    order: nothing\n"
		stored    = "  store_relayed_bindings:\n"
		icmp      = "  icmp_options:\n    list: false\n"
		ignored   = "  router_advertisement_ignored_options:\n"
		check     = "    own: [{kind: own, set: DiffSuppressFunc, to: \"\", why: A test.}, {kind: own, set: ValidateFunc, to: \"\", why: A test.}]\n"
		byHand    = "in_use:\n  queue: >-\n    RouterOS deletes a queue type in use, and the interface shows its number, *8 (7.24.8, 7.25.3 and 7.26rc4,\n" +
			"    TestAccQueueInterfaceTypeInUse). The description says what to do.\n"
	)
	type state int
	const (
		measured state = iota
		withReason
		nothing
	)
	// reads puts what each state has of one argument into the files, and the rest has all others.
	reads := func(key string, answers ...readAnswers) func(*testing.T, *facts, state) {
		return func(t *testing.T, f *facts, s state) {
			f.reads = restRead(t, f, nil)
			delete(f.reads["the rest"], key)
			f.reads["7.25.3"] = map[string]readAnswers{key: answers[s]}
		}
	}
	as := func(v, shown string) map[string]string { return map[string]string{v: shown} }
	forMenu := func(f *facts, do func(probeDump)) {
		for _, v := range slices.Sorted(maps.Keys(f.probes)) {
			do(f.probes[v])
		}
	}
	for kind, tt := range map[string]struct {
		resource string
		put      func(*testing.T, *facts, state)
		gap      string
		person   []string // the answer of a person in the own part, nil where nobody can give one, and none where it has one
		part     []string // the own part without that
	}{
		"added": {relay, func(_ *testing.T, f *facts, s state) {
			forMenu(f, func(p probeDump) {
				if s != measured {
					delete(p.Menus, relayMenu)
				}
				if s == withReason {
					p.Menus[relayMenu] = menuFresh{Why: reason}
				}
			})
		}, "gap: required: which arguments add refuses to go without", []string{"replaced: {}\n", "replaced: {}\nrequired: [name, interface, dhcp_server]\n",
			options, options + "    quiet: false\n", "  dhcp_server:\n", "  dhcp_server:\n    quiet: false\n"}, nil},
		"lists": {relay, func(_ *testing.T, f *facts, s state) {
			forMenu(f, func(p probeDump) {
				if s != measured {
					delete(p.Args, relayMenu+" dhcp-options")
				}
				if s == withReason {
					p.Args[relayMenu+" dhcp-options"] = argBehavior{Obs: obsUnknown, Why: reason}
				}
			})
		}, "gap: dhcp_options: list: one value or several", []string{}, []string{options, "  dhcp_options:\n    order: nothing\n"}},
		"cleared": {relay, func(_ *testing.T, f *facts, s state) {
			for _, v := range slices.Sorted(maps.Keys(f.cleared)) {
				if s != measured {
					delete(f.cleared[v], relayMenu+" store-relayed-bindings")
				}
				if s == withReason {
					f.cleared[v][relayMenu+" store-relayed-bindings"] = clearBehavior{Obs: clearUnknown, Why: reason}
				}
			}
		}, "gap: store_relayed_bindings: removal: what clears it", []string{"  keep: [delay_threshold]\n", "  keep: [delay_threshold]\n  no: [store_relayed_bindings]\n"}, nil},
		"cleared, with an unset": {raw, func(_ *testing.T, f *facts, s state) {
			for _, v := range slices.Sorted(maps.Keys(f.cleared)) {
				if s != measured {
					delete(f.cleared[v], "/ipv6/firewall/raw icmp-options")
				}
				if s == withReason {
					f.cleared[v]["/ipv6/firewall/raw icmp-options"] = clearBehavior{Obs: clearUnknown, Why: reason}
				}
			}
		}, "gap: icmp_options: removal: unset, if you know that it clears it", []string{"removal:\n", "removal:\n  unset: [icmp_options]\n"}, nil},
		"addresses": {relay, func(_ *testing.T, f *facts, s state) {
			for _, v := range slices.Sorted(maps.Keys(f.addresses)) {
				if s != measured {
					delete(f.addresses[v], relayMenu+" link-address")
				}
				if s == withReason {
					f.addresses[v][relayMenu+" link-address"] = addressAnswers{why: reason}
				}
			}
		}, "gap: link_address: DiffSuppressFunc and ValidateFunc: what RouterOS makes of an address", []string{link, link + check}, nil},
		"reads: shown": {relay, reads(relayMenu+" delay-threshold", readAnswers{shown: as("5s", "5s")}, readAnswers{why: reason}, readAnswers{}),
			"gap: delay_threshold: reads: nobody has read back what somebody wrote to it", []string{delay, delay + "    reads: {\"?\": A test.}\n"}, nil},
		"reads: by": {nd, reads("/ipv6/nd/settings router-advertisement-ignored-options", readAnswers{shown: as("mtu", "mtu"), by: as(byAny, goneName)},
			readAnswers{shown: as("mtu", "mtu"), by: as(byNot, reason)}, readAnswers{shown: as("mtu", "mtu")}),
			"gap: router_advertisement_ignored_options: reads: nobody has asked whether a write", []string{ignored, ignored + "    reads: {\"by@?\": A test.}\n"}, nil},
		"reads: gone": {queue, reads("/queue/interface queue", readAnswers{shown: as("default-small", "default-small"), gone: as("/queue/type", goneNumber)},
			readAnswers{shown: as("default-small", "default-small"), why: noUseOf + reason}, readAnswers{shown: as("default-small", "default-small")}),
			"in_use: queue seems to name an item of another menu", []string{}, []string{byHand, ""}},
		// What a part means that RouterOS added, a person says only after a new item was asked.
		"reads: fresh": {raw, reads("/ipv6/firewall/raw icmp-options", readAnswers{shown: as("128", "128:0"), fresh: as("128", "128")},
			readAnswers{shown: as("128", "128:0"), why: "128" + onNew + reason}, readAnswers{shown: as("128", "128:0")}),
			"gap: icmp_options: reads: RouterOS reads 128 back as 128:0, with :0 added, and nobody has asked a new item", nil, []string{icmp, icmp + "    reads: {\"128\": A test.}\n"}},
	} {
		t.Run(kind, func(t *testing.T) {
			generate := func(s state, pairs []string) error {
				f := testFacts(t)
				f.cleared["7.25.3"]["/queue/interface queue"] = clearBehavior{Obs: clearDone, Ways: []string{"only-hardware-queue"}, Value: "default-small"}
				tt.put(t, f, s)
				_, err := f.generate(ownWith(t, tt.resource, pairs...))
				return err
			}
			said(t, generate(measured, tt.part), "")
			if tt.person != nil && kind != "lists" { // list of the own part also says it to the reader
				said(t, generate(measured, tt.person), "leave ") // it out: the answer of RouterOS counts
			}
			for s, why := range map[state]string{withReason: reason, nothing: noAnswer} {
				err := generate(s, tt.part)
				said(t, err, tt.gap)
				said(t, err, why)
				if tt.person != nil {
					said(t, generate(s, tt.person), "")
				}
			}
		})
	}
}

// Every folder of the probe and every answer in it has its entry in the test above.
func TestEveryAnswerIsKnown(t *testing.T) {
	known := map[string]string{
		"added": "", "lists": "", "cleared": "", "addresses": "", "reads": "",
		"syntax": "what the generator starts from: without a dump there is no argument",
		"menus":  "the same for the commands of a menu and what it can unset, which cleared/ has to prove",
		"unset":  "for the resources that are there: mikrotik_unset_fields.go is compared with it",
	}
	files, err := filepath.Glob("*/7.25.3.txt")
	if err != nil || len(files) < 5 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		if _, ok := known[filepath.Dir(file)]; !ok {
			t.Errorf("%s: what does the generator do without an answer there? Add it to TestEveryAnswerHasThreeStates", file)
		}
	}
	answers := []string{"shown", "gone", "fresh", "by", "why"}
	for i, of := 0, reflect.TypeOf(readAnswers{}); i < of.NumField(); i++ {
		if !slices.Contains(answers, of.Field(i).Name) {
			t.Errorf("reads/: the same for %s", of.Field(i).Name)
		}
	}
}
