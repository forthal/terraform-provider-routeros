package routeros

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Whether the name that a VRF had is free for another one, which the manual does not say: the
// common test renames a VRF and turns it off, and RouterOS then refuses a new one with the old
// name ("vrf name already exists"), also after the VRF is removed. Each case has a name of its
// own, as a name that is never free again would spoil the next one.
func TestAccIpVrfOldName(t *testing.T) {
	testRequireCHR(t, "a name can stay taken until the router starts again")
	const path = "/ip/vrf"
	const wait = 5 * time.Second
	on, off := MikrotikItem{"disabled": "no"}, MikrotikItem{"disabled": "yes"}
	for i, tt := range []struct {
		name   string
		start  MikrotikItem
		writes []string // new is the rename, back the one to the old name
	}{
		{"nothing", on, nil},
		{"turned off", on, []string{"off"}},
		{"renamed", on, []string{"new"}},
		{"renamed and turned off in one write", on, []string{"new+off"}},
		{"renamed, then turned off", on, []string{"new", "off"}},
		{"turned off, then renamed", on, []string{"off", "new"}},
		{"renamed while off", off, []string{"new"}},
		{"renamed while off, then turned on", off, []string{"new", "on"}},
		{"renamed and turned off, then on", on, []string{"new+off", "on"}},
		{"renamed and turned off, then renamed back", on, []string{"new+off", "back"}},
		{"renamed and turned off, then renamed back and turned on", on, []string{"new+off", "back+on"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testWithClients(t, func(t *testing.T, c Client) {
				transport := "api"
				if c.GetTransport() == TransportREST {
					transport = "rest"
				}
				old := fmt.Sprintf("t068-%s-%d", transport, i)
				testAddItem(t, c, "/interface/bridge", MikrotikItem{"name": "t068-vrf"})
				// add tells whether RouterOS takes a VRF with the old name, and removes it again.
				add := func() string {
					t.Helper()
					res, err := CreateItem(t.Context(), MikrotikItem{"name": old, "interfaces": "none", "disabled": "yes"}, path, c)
					if err != nil && strings.Contains(err.Error(), "vrf name already exists") {
						return "refused (already exists)"
					}
					if err != nil {
						return "refused (" + err.Error() + ")"
					}
					if err := DeleteItem(&ItemId{Id, res.GetID(Id)}, path, c); err != nil {
						t.Errorf("removing the second VRF: %v", err)
					}
					return "accepted"
				}
				// has tells which menus have an item with the old name.
				has := func() string {
					t.Helper()
					var menus []string
					for _, menu := range []string{path, "/routing/table", "/interface"} {
						items, err := ReadItemsFiltered([]string{"name=" + old}, menu, c)
						if err != nil {
							t.Fatalf("reading %s: %v", menu, err)
						}
						if len(*items) > 0 {
							menus = append(menus, menu)
						}
					}
					if len(menus) == 0 {
						return "no menu has it"
					}
					return "in " + strings.Join(menus, " and ")
				}
				ask := func(when string) string {
					t.Helper()
					now := add()
					if now != "accepted" {
						time.Sleep(wait)
						now += fmt.Sprintf(", after %s %s", wait, add())
					}
					return fmt.Sprintf("%s: %s, a new VRF with it is %s", when, has(), now)
				}

				item := MikrotikItem{"name": old, "interfaces": "t068-vrf", "disabled": tt.start["disabled"]}
				res, err := CreateItem(t.Context(), item, path, c)
				if err != nil {
					t.Fatal(err)
				}
				id := &ItemId{Id, res.GetID(Id)}
				removed := false
				t.Cleanup(func() {
					if removed {
						return
					}
					if err := DeleteItem(id, path, c); err != nil {
						t.Errorf("removing the VRF: %v", err)
					}
				})
				name := old
				var refused []string
				for _, write := range tt.writes {
					change := MikrotikItem{}
					for _, part := range strings.Split(write, "+") {
						switch part {
						case "new":
							change["name"] = old + "-new"
						case "back":
							change["name"] = old
						case "on", "off":
							change["disabled"] = map[string]string{"on": "no", "off": "yes"}[part]
						}
					}
					if _, err := UpdateItem(id, path, change, c); err != nil {
						refused = append(refused, fmt.Sprintf("%s is refused (%v)", write, err))
					} else if change["name"] != "" {
						name = change["name"]
					}
				}
				out := strings.Join(refused, ", ")
				if name != old {
					out = strings.TrimPrefix(out+"; "+ask("the old name"), "; ")
				}
				if err := DeleteItem(id, path, c); err != nil {
					t.Fatalf("removing the VRF: %v", err)
				}
				removed = true
				out = strings.TrimPrefix(out+"; "+ask("once the VRF is removed"), "; ")
				if tt.writes == nil && !strings.HasSuffix(out, "is accepted") {
					t.Errorf("the name of a VRF that is removed is not free, so the other cases say nothing: %s", out)
				}
				testAnswer(t, "%s: %s", tt.name, out)
			})
		})
	}
}
