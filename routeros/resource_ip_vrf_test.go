package routeros

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// RouterOS keeps the old name of a VRF that one write renames and turns off, which is why updateVrf takes two
// writes. This test fails when a release does not do it any more. The name stays taken after the test, so it is another
// one in each run.
func TestAccIpVrfOldName(t *testing.T) {
	testRequireCHR(t, "a name stays taken, and nobody has measured for how long")
	testWithClients(t, func(t *testing.T, c Client) {
		for i, tt := range []struct {
			name   string
			writes []MikrotikItem
			held   bool
		}{
			{"one write", []MikrotikItem{{"name": "-new", "disabled": "yes"}}, true},
			{"two writes, as the provider does", []MikrotikItem{{"disabled": "yes"}, {"name": "-new", "disabled": "yes"}}, false},
		} {
			t.Run(tt.name, func(t *testing.T) {
				old := fmt.Sprintf("t068-%d-%d", time.Now().UnixMilli(), i)
				testAddItem(t, c, "/interface/bridge", MikrotikItem{"name": old + "-port"})
				vrf := func(name string) (*ItemId, error) {
					res, err := CreateItem(t.Context(), MikrotikItem{"name": name, "interfaces": old + "-port"}, "/ip/vrf", c)
					return &ItemId{Id, res.GetID(Id)}, err
				}
				remove := func(id *ItemId) {
					if err := DeleteItem(id, "/ip/vrf", c); err != nil {
						t.Error(err)
					}
				}
				id, err := vrf(old)
				if err != nil {
					t.Fatal(err)
				}
				for _, write := range tt.writes {
					if name, ok := write["name"]; ok {
						write["name"] = old + name
					}
					if _, err := UpdateItem(id, "/ip/vrf", write, c); err != nil {
						t.Error(err)
					}
				}
				remove(id)
				// A VRF that is on gets the old name when it goes off first, also one that RouterOS keeps.
				if id, err = vrf(old + "-other"); err != nil {
					t.Fatal(err)
				}
				for _, write := range []MikrotikItem{{"disabled": "yes"}, {"name": old, "disabled": "yes"}} {
					if _, err := UpdateItem(id, "/ip/vrf", write, c); err != nil {
						t.Errorf("the old name for a VRF that is off: %v", err)
					}
				}
				remove(id)
				for name, held := range map[string]bool{old: tt.held, old + "-new": false} {
					id, err := vrf(name)
					switch {
					case err == nil && held:
						t.Errorf("RouterOS %s does not keep the old name any more: updateVrf is only for older releases", RouterOSVersion)
					case err != nil && (!held || !strings.Contains(err.Error(), "vrf name already exists")):
						t.Errorf("a new VRF with the name %s: %v", name, err)
					}
					if err == nil {
						remove(id)
					}
				}
			})
		}
	})
}
