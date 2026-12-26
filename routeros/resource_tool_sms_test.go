package routeros

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Which form RouterOS keeps of allowed-number, and what empties it: every write without it (lostFields). There is no
// modem, so nobody can send a message.
func TestAccToolSmsAllowedNumber(t *testing.T) {
	const path, number = "/tool/sms", "+447700900001"
	testRequireCHR(t, "it says who can run scripts by SMS")
	others := MikrotikItem{"channel": "1", "polling": "yes", "port": "none", "receive-enabled": "yes",
		"remove-sent-sms-after-send": "yes", "secret": "t068", "sms-storage": "modem"}
	var fields []string
	for field := range others {
		fields = append(fields, field)
	}
	slices.Sort(fields)
	testWithClients(t, func(t *testing.T, _ Client) {
		testRestoreItem(t, path, nil, append(slices.Clone(fields), "!allowed-number")...)
		// after empties the numbers, writes the items one after the other, and tells what there is then.
		after := func(items ...MikrotikItem) string {
			t.Helper()
			for _, item := range slices.Concat([]MikrotikItem{{"allowed-number": ""}}, items) {
				if err := testSet(path, item); err != nil {
					return clearError(err)
				}
			}
			item, err := testReadItem(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			return fmt.Sprintf("%q", item["allowed-number"])
		}
		ask := func(name string, answers []string) {
			t.Run(name, func(t *testing.T) { testAnswer(t, "%s", strings.Join(answers, "; ")) })
		}
		var forms, with, then []string
		for _, form := range []string{number, "447700900001", number + ",+447700900002", "+447700900002," + number, number + "," + number} {
			forms = append(forms, form+": "+after(MikrotikItem{"allowed-number": form}))
		}
		all := MikrotikItem{"allowed-number": number}
		for _, field := range fields {
			all[field] = others[field]
			with = append(with, field+": "+after(MikrotikItem{"allowed-number": number, field: others[field]}))
			then = append(then, field+": "+after(MikrotikItem{"allowed-number": number}, MikrotikItem{field: others[field]}))
		}
		ask("forms", forms)
		ask("in one request with", with)
		ask("and then", then)
		ask("all", []string{"in one request: " + after(all)})
	})
}

// The PIN goes to the router only when it changes (sentOnChange), so no other write may clear it, as each clears the
// numbers. Only on a virtual router, which has no card to lock: three wrong PINs would lock it.
func TestAccToolSmsPinStays(t *testing.T) {
	testRequireCHR(t, "it writes a PIN that is wrong for any card")
	testSmsFieldStays(t, "sim-pin", "4711", MikrotikItem{"allowed-number": "+447700900001", "channel": "1", "polling": "yes",
		"port": "none", "receive-enabled": "yes", "remove-sent-sms-after-send": "yes", "secret": "t068", "sms-storage": "modem"})
}

// A secret that only the router has is not in the writes of Terraform. Without it a message of anybody runs a script.
func TestAccToolSmsSecretStays(t *testing.T) {
	testRequireCHR(t, "it says who can run scripts by SMS")
	testSmsFieldStays(t, "secret", "t068-stays", MikrotikItem{"allowed-number": "+447700900001", "channel": "1", "polling": "yes",
		"port": "none", "receive-enabled": "yes", "remove-sent-sms-after-send": "yes", "sim-pin": "4711", "sms-storage": "modem"})
}

// testSmsFieldStays tells whether a secret field of /tool/sms is still there after a write of each other one, and of all
// of them. The answers do not have its value.
func testSmsFieldStays(t *testing.T, field, value string, others MikrotikItem) {
	t.Helper()
	const path = "/tool/sms"
	fields := slices.Sorted(maps.Keys(others))
	empty := []string{field} // The secrets among them have to be empty before, and are after.
	if _, ok := others["sim-pin"]; ok {
		empty = append(empty, "sim-pin")
	}
	if item, err := testReadItem(path, nil); err != nil || slices.ContainsFunc(empty, func(name string) bool { return item[name] != "" }) {
		t.Fatalf("the router has a value of %v already, or cannot be read: %v", empty, err)
	}
	refused := func(err error) string {
		text := clearError(err)
		for _, secret := range []string{value, others["sim-pin"], others["secret"]} {
			if secret != "" {
				text = strings.ReplaceAll(text, secret, "(hidden)")
			}
		}
		return "refused: " + text
	}
	testWithClients(t, func(t *testing.T, _ Client) {
		testRestoreItem(t, path, nil, slices.Concat([]string{"!allowed-number"}, slices.DeleteFunc(slices.Clone(fields),
			func(name string) bool { return name == "allowed-number" || slices.Contains(empty, name) }))...)
		t.Cleanup(func() {
			for _, name := range empty {
				if err := testSet(path, MikrotikItem{name: ""}); err != nil {
					t.Errorf("%s was not cleared: %s", name, refused(err))
				}
			}
		})
		// after writes the field and then the item, and tells what is there then.
		after := func(item MikrotikItem) string {
			t.Helper()
			for _, write := range []MikrotikItem{{field: value}, item} {
				if len(write) == 0 {
					continue
				}
				if err := testSet(path, write); err != nil {
					return refused(err)
				}
			}
			now, err := testReadItem(path, nil)
			switch {
			case err != nil:
				t.Fatal("the settings cannot be read")
			case now[field] == value:
				return "stays"
			case now[field] == "":
				return "cleared"
			}
			return "another value"
		}
		alone := after(nil)
		if alone != "stays" {
			testAnswer(t, "%s alone: %s", field, alone)
			t.Fatalf("%s cannot be read back, so nothing is known about the other writes", field)
		}
		var answers []string
		for _, name := range fields {
			got := after(MikrotikItem{name: others[name]})
			answers = append(answers, name+": "+got)
			if got != "stays" {
				t.Errorf("after a write of %s: %s", name, got)
			}
		}
		answers = append(answers, "all of them: "+after(maps.Clone(others)), "an empty one: "+after(MikrotikItem{field: ""}))
		testAnswer(t, "%s", strings.Join(answers, "; "))
	})
}

// What the example has, without a modem: the next plan is empty.
func TestAccToolSmsNumbers(t *testing.T) {
	const sms = "routeros_tool_sms.test"
	testRequireCHR(t, "it says who can run scripts by SMS")
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			testRestoreItem(t, "/tool/sms", nil, "!allowed-number", "port", "receive-enabled", "secret")
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{{
					Config: providerConfig + `
resource "routeros_tool_sms" "test" {
  port            = "none"
  receive_enabled = true
  allowed_number  = ["+447700900001", "+447700900002"]
  secret          = "t068"
}
`,
					Check: resource.TestCheckResourceAttr(sms, "allowed_number.#", "2"),
				}},
			})
		})
	}
}

// The secret, the number and receive_enabled, removed alone and together: no removal leaves a router that goes on
// receiving messages without the secret that it had.
func TestRemovedSmsSecret(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const name, on, secret, number = "routeros_tool_sms", "receive_enabled = true", `secret = "t055-secret"`, `allowed_number = ["+447700900001"]`
	const refusal, none, off = "goes on receiving messages", "No changes", "receive_enabled = true -> null"
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleToolSms})
	have := f.menus["/tool/sms"][0]
	byHand := func(item MikrotikItem) {
		f.mu.Lock()
		defer f.mu.Unlock()
		have.set(item)
	}
	byHand(MikrotikItem{"receive-enabled": "no", "secret": "", "allowed-number": "", "port": "none"})
	open := 0 // writes after which the router receives without a secret
	f.broken = func(_, _ string, sent MikrotikItem) bool {
		after := maps.Clone(have)
		after.set(sent)
		if BoolFromMikrotikJSON(after["receive-enabled"]) && after["secret"] == "" {
			open++
		}
		return false
	}
	onRouter := func(enabled, secret, number string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if have["receive-enabled"] != enabled || have["secret"] != secret || have["allowed-number"] != number {
			t.Errorf("the router has %v, want receive-enabled=%s secret=%s allowed-number=%s", have, enabled, secret, number)
		}
	}
	sms := func(args ...string) string {
		return fmt.Sprintf("resource %q \"test\" {\n  %s\n}\n", name, strings.Join(args, "\n  "))
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(command, config string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), append(want, "!t055-secret")...)
	}
	const plan, refused, apply = "plan", "!plan", "apply -auto-approve"

	run(apply, sms(on, secret, number), "1 added")
	onRouter("yes", "t055-secret", "+447700900001")

	// One of them.
	run(refused, sms(on, number), refusal, `Set secret = ""`)
	run(plan, sms(on, secret), `- "+447700900001"`)
	run(plan, sms(secret, number), off)
	run(apply, sms(secret, number), "1 changed")
	onRouter("no", "t055-secret", "+447700900001")

	// What somebody turns on by hand stays, and counts.
	byHand(MikrotikItem{"receive-enabled": "yes"})
	run(plan, sms(secret, number), none)
	run(refused, sms(number), refusal)
	byHand(MikrotikItem{"receive-enabled": "no"})
	run(apply, sms(number), "1 changed")
	onRouter("no", "", "+447700900001")

	// No way around it with two applies: the secret is gone, and receive_enabled comes back.
	const missing = "neither the configuration nor the router"
	run(refused, sms(on, number), missing, `set secret = ""`)
	byHand(MikrotikItem{"secret": "by-hand"})
	run(plan, sms(on, number), "1 to change", "!by-hand")
	byHand(MikrotikItem{"secret": hiddenSecret}) // as an account without the policy sensitive reads it
	run(refused, sms(on, number), "hidden from", "the policy sensitive")
	byHand(MikrotikItem{"secret": ""})
	run(plan, sms(on, number, `secret = ""`), "1 to change")
	run(plan, sms("receive_enabled = false", number), "receive_enabled = false")

	// What the plan does not know yet, the apply does.
	input := func(value string, args ...string) string {
		return "resource \"terraform_data\" \"it\" {\n  input = " + value + "\n}\n" + sms(args...)
	}
	const known = "terraform_data.it.output"
	enabled, theSecret := input("true", "receive_enabled = "+known, number), input(`"t055-unknown"`, on, number, "secret = "+known)
	run(plan, enabled, "1 to add, 1 to change")
	run("!"+apply, enabled, missing)
	onRouter("no", "", "+447700900001")
	run(plan, theSecret, "2 to change")
	run(apply, theSecret, "2 changed")
	onRouter("yes", "t055-unknown", "+447700900001")
	run(apply, sms(number), off)

	// Two of them, and all.
	run(apply, sms(on, secret, number, "channel = 1"), "1 changed")
	run(refused, sms(on, "channel = 1"), refusal)
	run(apply, sms("channel = 1"), off, "1 changed")
	onRouter("no", "", "")
	run(plan, sms("channel = 1"), none)

	// After an import, too.
	run(apply, sms(on, secret, number), "1 changed")
	run("state rm "+name+".test", sms(on, secret, number))
	run("import "+name+".test .", sms(on, secret, number))
	run(refused, sms(on, number), refusal)
	run(apply, sms(number), off, "Warning", "1 changed")
	onRouter("no", "", "+447700900001")

	f.mu.Lock()
	if open > 0 {
		t.Errorf("%d write(s) after which the router receives messages without a secret", open)
	}
	f.mu.Unlock()

	// Who asks for it gets it.
	run(apply, sms(on, secret), "1 changed")
	run(apply, sms(on, `secret = ""`), "1 changed")
	onRouter("yes", "", "")
	run(plan, sms(on, `secret = ""`), none)
}

// The same on RouterOS: the secret does not go while the router receives, and receive_enabled goes off with its line.
func TestAccToolSmsSecretRemoved(t *testing.T) {
	testRequireCHR(t, "it says who can run scripts by SMS")
	config := func(args string) string {
		return providerConfig + "resource \"routeros_tool_sms\" \"test\" {\n  port = \"none\"\n" + args + "\n}\n"
	}
	onRouter := func(enabled bool, secret string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			item, err := testReadItem("/tool/sms", nil)
			if err == nil && (BoolFromMikrotikJSON(item["receive-enabled"]) != enabled || item["secret"] != secret) {
				err = fmt.Errorf("receive-enabled=%q and a secret of %d characters, want %v and %d", item["receive-enabled"], len(item["secret"]), enabled, len(secret))
			}
			return err
		}
	}
	const on, secret = "  receive_enabled = true\n", "  secret = \"t055\"\n"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			testRestoreItem(t, "/tool/sms", nil, "receive-enabled", "secret", "port")
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config(on + secret), Check: onRouter(true, "t055")},
					{Config: config(on), ExpectError: regexp.MustCompile(`goes\s+on\s+receiving\s+messages`)},
					{Config: config(secret), Check: onRouter(false, "t055")},
					{Config: config(on + secret), Check: onRouter(true, "t055")},
					{Config: config(""), Check: onRouter(false, "")},
					{Config: config(on), ExpectError: regexp.MustCompile(`neither\s+the\s+configuration\s+nor\s+the\s+router`)},
					{Config: config(on + "  secret = \"\"\n"), Check: onRouter(true, "")},
				},
			})
		})
	}
}

// The numbers that somebody put on the router stay when Terraform changes or clears another field, and go when their
// line is removed.
func TestSmsNumbersStay(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleToolSms})
	have := f.menus["/tool/sms"][0]
	numbers := func(want string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if have["allowed-number"] != want {
			t.Errorf("allowed-number=%s, want %s", have["allowed-number"], want)
		}
	}
	byHand := func(number string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		have.set(MikrotikItem{"allowed-number": number})
	}
	sms := func(args ...string) string {
		return fmt.Sprintf("resource \"routeros_tool_sms\" \"test\" {\n  %s\n}\n", strings.Join(args, "\n  "))
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(command, config string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
	const apply, two = "apply -auto-approve", "+447700900002,+447700900001"
	have.set(MikrotikItem{"secret": "", "receive-enabled": "no", "channel": "0"})

	byHand(two)
	run(apply, sms("channel = 1", `secret = "t055"`), "1 added")
	numbers(two)
	run(apply, sms("channel = 2", `secret = "t055"`), "1 changed")
	numbers(two)
	run(apply, sms("channel = 2"), "secret", "1 changed") // a write that clears
	numbers(two)
	byHand("+447700900003") // since the last apply
	run(apply, sms("channel = 3"), "1 changed", "!447700900003")
	numbers("+447700900003")
	run("destroy -auto-approve", sms("channel = 3"), "1 destroyed")
	numbers("+447700900003")

	// In the configuration they are its own, also none.
	const number = `allowed_number = ["+447700900001"]`
	run(apply, sms("channel = 3", number), "1 added")
	numbers("+447700900001")
	run(apply, sms("channel = 4", number), "1 changed")
	numbers("+447700900001")
	run(apply, sms("channel = 5"), `- "+447700900001"`, "1 changed")
	numbers("")
	byHand("+447700900003")
	run(apply, sms("channel = 5", "allowed_number = []"), "1 changed")
	numbers("")
}

// Without the numbers there is no write, as it would clear them.
func TestKeepLostFields(t *testing.T) {
	const path, number = "/tool/sms", "+447700900001"
	for name, tt := range map[string]struct {
		path       string
		item, want MikrotikItem
	}{
		"not in the write": {path, MikrotikItem{"channel": "1"}, MikrotikItem{"channel": "1", "allowed-number": number}},
		"set":              {path, MikrotikItem{"allowed-number": "+1"}, MikrotikItem{"allowed-number": "+1"}},
		"emptied":          {path, MikrotikItem{"allowed-number": ""}, MikrotikItem{"allowed-number": ""}},
		"unset":            {path, MikrotikItem{"!allowed-number": ""}, MikrotikItem{"!allowed-number": ""}},
		"another menu":     {"/tool/graphing", MikrotikItem{"store-every": "hour"}, MikrotikItem{"store-every": "hour"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &staticTestClient{items: []MikrotikItem{{"allowed-number": number}}}
			if err := keepLostFields(tt.item, tt.path, c); err != nil || !maps.Equal(tt.item, tt.want) {
				t.Errorf("%v, %v, want %v", tt.item, err, tt.want)
			}
		})
	}
	if err := keepLostFields(MikrotikItem{"channel": "1"}, path, failingReadClient{}); err == nil || !strings.Contains(err.Error(), "nothing was written") {
		t.Errorf("the numbers were not read, and the error is %v", err)
	}
}

// The same on RouterOS: numbers that Terraform does not have stay when it changes or clears another field.
func TestAccToolSmsNumbersStay(t *testing.T) {
	const path, two = "/tool/sms", "+447700900002,+447700900001"
	testRequireCHR(t, "it says who can run scripts by SMS")
	config := func(args string) string {
		return providerConfig + "resource \"routeros_tool_sms\" \"test\" {\n  port = \"none\"\n" + args + "\n}\n"
	}
	byHand := func(t *testing.T) {
		t.Helper()
		if err := testSet(path, MikrotikItem{"allowed-number": two}); err != nil {
			t.Fatal(err)
		}
	}
	numbers := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			item, err := testReadItem(path, nil)
			if err == nil && item["allowed-number"] != want {
				err = fmt.Errorf("RouterOS reports allowed-number = %q, want %q", item["allowed-number"], want)
			}
			return err
		}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testSetTransportEnv(t, name)
			testRestoreItem(t, path, nil, "!allowed-number", "channel", "secret", "port")
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{PreConfig: func() { byHand(t) }, Config: config("  channel = 1\n  secret = \"t055\""), Check: numbers(two)},
					{Config: config("  channel = 2\n  secret = \"t055\""), Check: numbers(two)},
					{Config: config("  channel = 2"), Check: numbers(two)},
					{Config: config("  channel = 3\n  allowed_number = [\"+447700900001\"]"), Check: numbers("+447700900001")},
					{Config: config("  channel = 4"), Check: numbers("")},
				},
			})
		})
	}
}

// The PIN goes to the router when it is new, and not with every change of another attribute.
func TestSmsPinSentOnce(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleToolSms})
	var pins []string
	f.broken = func(_, _ string, sent MikrotikItem) bool {
		if len(sent) > 0 {
			pin, ok := sent["sim-pin"]
			pins = append(pins, fmt.Sprintf("%s %t", pin, ok))
		}
		return false
	}
	tf := testTerraform{t, t.TempDir()}
	apply := func(args, want string) {
		t.Helper()
		f.mu.Lock()
		pins = nil
		f.mu.Unlock()
		tf.contains(tf.run(NewProviderServer, "resource \"routeros_tool_sms\" \"test\" {\n"+args+"\n}\n", "apply -auto-approve"), "Apply complete", "!0055")
		f.mu.Lock()
		defer f.mu.Unlock()
		if got := strings.Join(pins, ", "); got != want {
			t.Errorf("the writes had the PIN %q, want %q", got, want)
		}
	}
	apply("channel = 1\nsim_pin = \"0055\"", "0055 true")
	apply("channel = 2\nsim_pin = \"0055\"", " false")
	apply("channel = 2\nsim_pin = \"0055\"", "")
	apply("channel = 3\nsim_pin = \"10055\"", "10055 true")
}
