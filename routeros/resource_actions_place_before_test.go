package routeros

import (
	"fmt"
	"maps"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The update of a rule must not send place_before, and must not change the
// schema that every rule of the resource shares: Terraform updates rules in
// parallel, and creates read the same schema.
func TestSchemaWithSkipFieldsPlaceBefore(t *testing.T) {
	for name, res := range map[string]*schema.Resource{
		"routeros_ip_firewall_filter":   ResourceIPFirewallFilter(),
		"routeros_ipv6_firewall_filter": ResourceIPv6FirewallFilter(),
		// No skip list of their own: their update dereferenced a nil schema.
		"routeros_capsman_access_list": ResourceCapsManAccessList(),
		"routeros_wifi_access_list":    ResourceWifiAccessList(),
	} {
		t.Run(name, func(t *testing.T) {
			s := res.Schema
			var before interface{}
			if sf, ok := s[MetaSkipFields]; ok {
				before = sf.Default
			}

			var wg sync.WaitGroup
			for i := 0; i < 20; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					c := schemaWithSkipFields(s, KeyPlaceBefore)
					skip := loadSkipFields(c[MetaSkipFields].Default.(string))
					if _, ok := skip[KeyPlaceBefore]; !ok {
						t.Errorf("place_before is not skipped: %v", c[MetaSkipFields].Default)
					}
					if before != nil {
						for f := range loadSkipFields(before.(string)) {
							if _, ok := skip[f]; !ok {
								t.Errorf("%s is no longer skipped", f)
							}
						}
					}
				}()
			}
			wg.Wait()

			sf, ok := s[MetaSkipFields]
			switch {
			case before == nil && ok:
				t.Errorf("the shared schema got a skip list: %v", sf.Default)
			case before != nil && sf.Default != before:
				t.Errorf("the shared skip list changed: %v, was %v", sf.Default, before)
			}
		})
	}
}

// Without fields the copy skips what the schema skips. It is still a copy: the
// update of a queue type changes an attribute in it.
func TestSchemaWithSkipFieldsNone(t *testing.T) {
	own := PropSkipFields("a", "b")
	for name, s := range map[string]map[string]*schema.Schema{
		"no list":  {KeyName: PropNameForceNewRw},
		"own list": {KeyName: PropNameForceNewRw, MetaSkipFields: own},
	} {
		t.Run(name, func(t *testing.T) {
			want := maps.Clone(s)
			c := schemaWithSkipFields(s)
			if !maps.Equal(c, want) {
				t.Errorf("got %v, want %v", c, want)
			}
			c[KeyName] = PropCommentRw
			delete(c, MetaSkipFields)
			if !maps.Equal(s, want) || own.Default != `"a","b"` {
				t.Errorf("the shared schema changed: %v", s)
			}
		})
	}
}

// An update of any resource that takes place_before sends no place-before
// and leaves the shared schema as it is.
func TestUpdateSkipsPlaceBeforeInEveryResource(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	for name, attrs := range map[string]string{
		"routeros_ip_firewall_filter":      `chain = "forward"` + "\n" + `action = "accept"`,
		"routeros_ip_firewall_nat":         `chain = "srcnat"` + "\n" + `action = "masquerade"`,
		"routeros_ip_firewall_mangle":      `chain = "forward"` + "\n" + `action = "passthrough"`,
		"routeros_ip_firewall_raw":         `chain = "prerouting"` + "\n" + `action = "accept"`,
		"routeros_ipv6_firewall_filter":    `chain = "forward"` + "\n" + `action = "accept"`,
		"routeros_ipv6_firewall_nat":       `chain = "srcnat"` + "\n" + `action = "masquerade"`,
		"routeros_ipv6_firewall_mangle":    `chain = "forward"` + "\n" + `action = "passthrough"`,
		"routeros_interface_bridge_filter": `chain = "forward"` + "\n" + `action = "accept"`,
		"routeros_capsman_access_list":     `action = "accept"`,
		"routeros_wifi_access_list":        `action = "accept"`,
	} {
		t.Run(name, func(t *testing.T) {
			p := Provider()
			r := p.ResourcesMap[name]
			before := ""
			if sf, ok := r.Schema[MetaSkipFields]; ok {
				before = sf.Default.(string)
			}

			c := &ruleTestClient{items: map[string]MikrotikItem{}}
			// The shared schema stays as it is also while the update runs:
			// changing it for one update changes it for those running at the
			// same time.
			c.onUpdate = func() error {
				if sf, ok := r.Schema[MetaSkipFields]; ok && sf.Default.(string) != before {
					return fmt.Errorf("shared skip list changed during the update: %s", sf.Default)
				}
				return nil
			}
			config := func(comment string) string {
				return fmt.Sprintf("resource %q \"test\" {\n%s\ncomment = %q\nplace_before = \"*99\"\n}\n", name, attrs, comment)
			}
			testRuleUnitTest(t, p, c,
				resource.TestStep{Config: config("one")},
				resource.TestStep{Config: config("two"), Check: func(*terraform.State) error {
					if len(c.updates) == 0 {
						return fmt.Errorf("no update sent")
					}
					if len(c.errs) > 0 {
						return c.errs[0]
					}
					for _, u := range c.updates {
						if _, ok := u["place-before"]; ok {
							return fmt.Errorf("update sends place-before: %v", u)
						}
					}
					return nil
				}},
			)

			after := ""
			if sf, ok := r.Schema[MetaSkipFields]; ok {
				after = sf.Default.(string)
			}
			if after != before {
				t.Fatalf("shared skip list changed:\n%s\nwant\n%s", after, before)
			}
		})
	}
}
