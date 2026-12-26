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

// Which form RouterOS keeps of allowed-number, and what empties it: alone the probe wrote one number
// and read it back, and together with the other settings it was empty. There is no modem, so
// nobody can send a message.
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
				},
			})
		})
	}
}
