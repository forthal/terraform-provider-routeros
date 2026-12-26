package routeros

import (
	"errors"
	"testing"
)

func TestDeleteNdProxy(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		items []MikrotikItem
		fail  error
		want  []crudMethod
	}{
		"with its interface":      {items: []MikrotikItem{{".id": "*1", "interface": "bridge"}}, want: []crudMethod{crudDelete}},
		"the interface is gone":   {items: []MikrotikItem{{".id": "*1", "interface": "*429"}}, want: []crudMethod{crudUpdate, crudDelete}},
		"the proxy is gone":       {},
		"RouterOS refuses it all": {items: []MikrotikItem{{".id": "*1", "interface": "*429"}}, fail: errors.New("failure"), want: []crudMethod{crudUpdate}},
	} {
		for _, transport := range []TransportType{TransportREST, TransportAPI} {
			t.Run(name, func(t *testing.T) {
				r := ResourceIpv6NdProxy()
				c := &staticTestClient{transport: transport, items: tt.items, fail: tt.fail}
				d := r.TestResourceData()
				d.SetId("*1")
				diags := r.DeleteContext(t.Context(), d, c)
				if diags.HasError() != (tt.fail != nil) || (d.Id() == "") != (tt.fail == nil) {
					t.Fatalf("ID %q after %v", d.Id(), diags)
				}
				// Without an item the removal can be sent all the same: RouterOS has nothing to remove.
				if len(tt.items) > 0 && len(c.writes) != len(tt.want) {
					t.Fatalf("got %v, want %v", c.writes, tt.want)
				}
				for i, w := range c.writes[:len(tt.want)] {
					if w.method != tt.want[i] {
						t.Errorf("got %v, want %v", c.writes, tt.want)
					}
					if w.method == crudUpdate && (w.item["interface"] != "lo" || w.item["disabled"] != "yes") {
						t.Errorf("sent %v", w.item)
					}
				}
			})
		}
	}
}
