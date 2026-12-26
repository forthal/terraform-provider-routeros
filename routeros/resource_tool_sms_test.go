package routeros

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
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
