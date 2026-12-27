package routeros

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// vrfQuestion has two bridges and the VRFs that a test makes of them.
type vrfQuestion struct {
	c       Client
	name    string // of the VRF at first; all others start with it, too
	bridges map[string]string
}

func newVrfQuestion(t *testing.T, c Client, name string) *vrfQuestion {
	t.Helper()
	q := &vrfQuestion{c: c, name: name, bridges: map[string]string{}}
	t.Cleanup(func() {
		for _, bridge := range slices.Sorted(maps.Keys(q.bridges)) {
			q.removeBridge(t, bridge)
		}
	})
	for _, bridge := range []string{name + "-a", name + "-b"} {
		res, err := CreateItem(t.Context(), MikrotikItem{"name": bridge}, "/interface/bridge", c)
		if err != nil {
			t.Fatalf("adding the bridge %s: %v", bridge, err)
		}
		q.bridges[bridge] = res.GetID(Id)
	}
	return q
}

func (q *vrfQuestion) removeBridge(t *testing.T, bridge string) {
	t.Helper()
	if err := DeleteItem(&ItemId{Id, q.bridges[bridge]}, "/interface/bridge", q.c); err != nil {
		t.Errorf("removing the bridge %s: %v", bridge, err)
	}
	delete(q.bridges, bridge)
}

// add makes a VRF, which is gone after the test.
func (q *vrfQuestion) add(t *testing.T, item MikrotikItem) (*ItemId, error) {
	t.Helper()
	res, err := CreateItem(t.Context(), item, "/ip/vrf", q.c)
	if err != nil {
		return nil, err
	}
	id := &ItemId{Id, res.GetID(Id)}
	t.Cleanup(func() {
		if id.Value != "" {
			q.remove(t, id)
		}
	})
	return id, nil
}

func (q *vrfQuestion) remove(t *testing.T, id *ItemId) {
	t.Helper()
	if err := DeleteItem(id, "/ip/vrf", q.c); err != nil {
		t.Errorf("removing the VRF %s: %v", id.Value, err)
	}
	id.Value = ""
}

// vrfAnswer is "accepted", or what RouterOS says.
func vrfAnswer(err error) string {
	switch {
	case err == nil:
		return "accepted"
	case strings.Contains(err.Error(), "vrf name already exists"):
		return "refused (vrf name already exists)"
	}
	return "refused (" + err.Error() + ")"
}

// try asks whether RouterOS takes a VRF, and removes it again.
func (q *vrfQuestion) try(t *testing.T, name, interfaces, disabled string) error {
	t.Helper()
	id, err := q.add(t, MikrotikItem{"name": name, "interfaces": interfaces, "disabled": disabled})
	if err == nil {
		q.remove(t, id)
	}
	return err
}

// shown is each item of the three menus whose name starts with the one of the test.
func (q *vrfQuestion) shown(t *testing.T) string {
	t.Helper()
	var out []string
	for _, menu := range []struct {
		path   string
		fields []string
	}{{"/ip/vrf", []string{"interfaces", "disabled", "invalid"}}, {"/routing/table", []string{"dynamic", "disabled", "invalid"}},
		{"/interface", []string{"type", "dynamic", "disabled", "running"}}} {
		items, err := ReadItems(nil, menu.path, q.c)
		if err != nil {
			t.Fatalf("reading %s: %v", menu.path, err)
		}
		var found []string
		for _, item := range *items {
			if !strings.HasPrefix(item["name"], q.name) || item["type"] == "bridge" {
				continue
			}
			one := item["name"]
			for _, field := range menu.fields {
				if v := item[field]; v != "" && v != "false" {
					one += " " + field + "=" + v
				}
			}
			found = append(found, one)
		}
		out = append(out, menu.path+": "+cmp.Or(strings.Join(found, ", "), "nothing"))
	}
	return strings.Join(out, "; ")
}

// When the old name of a VRF is free for another one, which the manual does not say: the common
// test renames a VRF and turns it off in one write, and RouterOS then refuses one with the old
// name that is on ("vrf name already exists"). It took one that is off. Each case has a name of
// its own, as a name that is never free again would spoil the next one.
func TestAccIpVrfOldName(t *testing.T) {
	testRequireCHR(t, "a name can stay taken until the router starts again")
	for i, tt := range []struct {
		start  string   // disabled of the VRF
		writes []string // what each write changes; new is the rename, back the one to the old name
	}{
		{"no", nil},
		{"no", []string{"off"}},
		{"no", []string{"new"}},
		{"no", []string{"interfaces"}},
		{"no", []string{"off+interfaces"}},
		{"no", []string{"new+interfaces"}},
		{"no", []string{"new+off"}},
		{"no", []string{"new+off+interfaces"}},
		{"no", []string{"new", "off"}},
		{"no", []string{"off", "new"}},
		{"no", []string{"new+off", "on"}},
		{"no", []string{"new+off", "back"}},
		{"no", []string{"new+off", "back+on"}},
		{"no", []string{"new+off", "back", "on"}},
		{"no", []string{"new+off", "on", "back"}},
		{"no", []string{"the bridge is removed"}},
		{"no", []string{"the bridge is removed", "new"}},
		{"yes", nil},
		{"yes", []string{"new"}},
		{"yes", []string{"new", "on"}},
		{"yes", []string{"new+on"}},
	} {
		title := strings.Join(append([]string{map[string]string{"no": "on", "yes": "off"}[tt.start]}, tt.writes...), ", then ")
		t.Run(title, func(t *testing.T) {
			testWithClients(t, func(t *testing.T, c Client) {
				old := fmt.Sprintf("t068-%s%d", map[bool]string{true: "r", false: "a"}[c.GetTransport() == TransportREST], i)
				q := newVrfQuestion(t, c, old)
				a, b := old+"-a", old+"-b"
				id, err := q.add(t, MikrotikItem{"name": old, "interfaces": a, "disabled": tt.start})
				if err != nil {
					t.Fatal(err)
				}
				// ask tries a VRF with another name first: a refusal of it would have another reason.
				ask := func() string {
					t.Helper()
					var out []string
					bridge := a
					if _, ok := q.bridges[a]; !ok {
						bridge = b
					}
					for _, new := range []struct{ what, name, interfaces, disabled string }{
						{"another name", old + "-other", bridge, "no"},
						{"on", old, bridge, "no"},
						{"on, without an interface", old, "none", "no"},
						{"off", old, bridge, "yes"},
					} {
						out = append(out, new.what+" "+vrfAnswer(q.try(t, new.name, new.interfaces, new.disabled)))
					}
					return "a new VRF: " + strings.Join(out, ", ")
				}
				out, name := []string{}, old
				for _, write := range tt.writes {
					change := MikrotikItem{}
					for _, part := range strings.Split(write, "+") {
						switch part {
						case "new":
							change["name"] = old + "-new"
						case "back":
							change["name"] = old
						case "interfaces":
							change["interfaces"] = b + "," + a
						case "on", "off":
							change["disabled"] = map[string]string{"on": "no", "off": "yes"}[part]
						}
					}
					if len(change) == 0 {
						q.removeBridge(t, a)
					} else if _, err := UpdateItem(id, "/ip/vrf", maps.Clone(change), c); err != nil {
						out = append(out, write+" is "+vrfAnswer(err))
					} else {
						name = cmp.Or(change["name"], name)
					}
				}
				out = append(out, q.shown(t))
				if name != old {
					out = append(out, ask())
				}
				q.remove(t, id)
				out = append(out, "removed: "+ask())
				if strings.Contains(out[len(out)-1], "refused") {
					time.Sleep(5 * time.Second)
					out = append(out, "after 5s: "+q.shown(t), ask())
				}
				testAnswer(t, "%s: %s", title, strings.Join(out, "; "))
			})
		})
	}
}

// The writes of TestAccIpVrfTest_basic one by one, with what the router shows after each. The
// names are others, as one can stay taken. REST asks for the one of the API first: that is what
// the test over the API left.
func TestAccIpVrfStepByStep(t *testing.T) {
	testRequireCHR(t, "a name can stay taken until the router starts again")
	testWithClients(t, func(t *testing.T, c Client) {
		const start = "t068-step"
		old := start
		if c.GetTransport() == TransportREST {
			old += "-rest"
		}
		q := newVrfQuestion(t, c, old)
		q.name = start // for shown
		a, b := old+"-a", old+"-b"
		first := MikrotikItem{"comment": "lifecycle", "disabled": "no", "interfaces": a, "name": old}
		second := MikrotikItem{"comment": "lifecycle changed", "disabled": "yes", "interfaces": b + "," + a, "name": old + "-changed"}
		step := 0
		say := func(what string, err error) {
			t.Helper()
			step++
			testAnswer(t, "%d. %s %s; %s", step, what, vrfAnswer(err), q.shown(t))
		}
		update := func(what string, id *ItemId, item MikrotikItem) {
			t.Helper()
			_, err := UpdateItem(id, "/ip/vrf", maps.Clone(item), c)
			say(what, err)
		}

		if old != start {
			say("a VRF with the name of the test over the API, and on, is asked for:", q.try(t, start, a, "no"))
		}
		id, err := q.add(t, MikrotikItem{"interfaces": a, "name": old})
		say("the name and the interfaces alone:", err)
		if err != nil {
			return
		}
		q.remove(t, id)
		say("removed:", nil)
		id, err = q.add(t, maps.Clone(first))
		say("the first values:", err)
		if err != nil {
			return
		}
		update("the second values:", id, second)
		update("the comment by hand:", id, MikrotikItem{"comment": "lifecycle"})
		other, err := q.add(t, maps.Clone(first))
		say("a second VRF with the first values:", err)
		if err != nil {
			other, err = q.add(t, MikrotikItem{"name": old, "interfaces": a, "disabled": "yes"})
			say("the same, and off:", err)
			if err == nil {
				update("and turned on:", other, MikrotikItem{"disabled": "no"})
			}
		}
		if other != nil {
			q.remove(t, other)
		}
		update("the first VRF turned on:", id, MikrotikItem{"disabled": "no"})
		say("a VRF with the old name, and on, is asked for:", q.try(t, old, a, "no"))
		q.remove(t, id)
		say("the first VRF is removed:", nil)
		say("a VRF with the old name, and on, is asked for:", q.try(t, old, a, "no"))
	})
}
