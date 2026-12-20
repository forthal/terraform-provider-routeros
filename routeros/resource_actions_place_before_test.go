package routeros

import (
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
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
