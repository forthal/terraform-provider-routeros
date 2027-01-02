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
	const refusal = "goes on receiving messages"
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
	tf, test, off := newTerraformCLI(t).hiding("t055-secret", "by-hand"), name+".test", planned{"receive_enabled": {true, nil}}

	tf.apply(sms(on, secret, number)).does("create " + test)
	onRouter("yes", "t055-secret", "+447700900001")

	// One of them.
	tf.planFails(sms(on, number)).refuses(test, refusal, `Set secret = ""`)
	tf.plan(sms(on, secret)).changes(test, planned{"allowed_number": {[]string{"+447700900001"}, nil}})
	tf.plan(sms(secret, number)).changes(test, off)
	tf.apply(sms(secret, number)).does("update " + test)
	onRouter("no", "t055-secret", "+447700900001")

	// What somebody turns on by hand stays, and counts.
	byHand(MikrotikItem{"receive-enabled": "yes"})
	tf.plan(sms(secret, number)).does()
	tf.planFails(sms(number)).refuses(test, refusal)
	byHand(MikrotikItem{"receive-enabled": "no"})
	tf.apply(sms(number)).does("update " + test)
	onRouter("no", "", "+447700900001")

	// No way around it with two applies: the secret is gone, and receive_enabled comes back.
	const missing = "neither the configuration nor the router"
	tf.planFails(sms(on, number)).refuses(test, missing, `set secret = ""`)
	byHand(MikrotikItem{"secret": "by-hand"})
	tf.plan(sms(on, number)).does("update " + test)
	byHand(MikrotikItem{"secret": hiddenSecret}) // as an account without the policy sensitive reads it
	tf.planFails(sms(on, number)).refuses(test, "hidden from", "the policy sensitive")
	byHand(MikrotikItem{"secret": ""})
	tf.plan(sms(on, number, `secret = ""`)).does("update " + test)
	tf.plan(sms("receive_enabled = false", number)).changes(test, planned{"receive_enabled": {nil, false}})

	// What the plan does not know yet, the apply does.
	input := func(value string, args ...string) string {
		return "resource \"terraform_data\" \"it\" {\n  input = " + value + "\n}\n" + sms(args...)
	}
	const known = "terraform_data.it.output"
	enabled, theSecret := input("true", "receive_enabled = "+known, number), input(`"t055-unknown"`, on, number, "secret = "+known)
	tf.plan(enabled).does("create terraform_data.it", "update "+test)
	tf.applyFails(enabled).refuses(test, missing)
	onRouter("no", "", "+447700900001")
	tf.plan(theSecret).does("update terraform_data.it", "update "+test)
	tf.apply(theSecret).does("update terraform_data.it", "update "+test)
	onRouter("yes", "t055-unknown", "+447700900001")
	tf.plan(sms(number)).changes(test, planned{"receive_enabled": {true, nil}, "secret": {"t055-unknown", nil}})
	tf.apply(sms(number)).does("delete terraform_data.it", "update "+test)

	// Two of them, and all.
	tf.apply(sms(on, secret, number, "channel = 1")).does("update " + test)
	tf.planFails(sms(on, "channel = 1")).refuses(test, refusal)
	tf.updates(sms("channel = 1"), test, planned{"receive_enabled": {true, nil}, "secret": {"t055-secret", nil}, "allowed_number": {[]string{"+447700900001"}, nil}})
	onRouter("no", "", "")
	tf.plan(sms("channel = 1")).does()

	// After an import, too.
	tf.apply(sms(on, secret, number)).does("update " + test)
	tf.stateRm(test)
	tf.imports(sms(on, secret, number), test, ".")
	tf.planFails(sms(on, number)).refuses(test, refusal)
	tf.plan(sms(number)).includes(test, planned{"receive_enabled": {true, nil}, "secret": {"t055-secret", nil}})
	tf.apply(sms(number)).does("update "+test).warns(test, "cleared on the router")
	onRouter("no", "", "+447700900001")

	f.mu.Lock()
	if open > 0 {
		t.Errorf("%d write(s) after which the router receives messages without a secret", open)
	}
	f.mu.Unlock()

	// Who asks for it gets it.
	tf.apply(sms(on, secret)).does("update " + test)
	tf.apply(sms(on, `secret = ""`)).does("update " + test)
	onRouter("yes", "", "")
	tf.plan(sms(on, `secret = ""`)).does()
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
	tf, test := newTerraformCLI(t), "routeros_tool_sms.test"

	const two = "+447700900002,+447700900001"
	have.set(MikrotikItem{"secret": "", "receive-enabled": "no", "channel": "0"})

	byHand(two)
	tf.apply(sms("channel = 1", `secret = "t055"`)).does("create " + test)
	numbers(two)
	tf.apply(sms("channel = 2", `secret = "t055"`)).does("update " + test)
	numbers(two)
	tf.updates(sms("channel = 2"), test, planned{"secret": {"t055", nil}}) // a write that clears
	numbers(two)
	byHand("+447700900003") // since the last apply
	tf.updates(sms("channel = 3"), test, planned{"channel": {2, 3}})
	numbers("+447700900003")
	tf.destroy(sms("channel = 3")).does("delete " + test)
	numbers("+447700900003")

	// In the configuration they are its own, also none.
	const number = `allowed_number = ["+447700900001"]`
	tf.apply(sms("channel = 3", number)).does("create " + test)
	numbers("+447700900001")
	tf.apply(sms("channel = 4", number)).does("update " + test)
	numbers("+447700900001")
	tf.updates(sms("channel = 5"), test, planned{"channel": {4, 5}, "allowed_number": {[]string{"+447700900001"}, nil}})
	numbers("")
	byHand("+447700900003")
	tf.apply(sms("channel = 5", "allowed_number = []")).does("update " + test)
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
