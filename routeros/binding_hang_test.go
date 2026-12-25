package routeros

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// bindingSimulated hangs at a binding after its server was removed while it still had an address.
type bindingSimulated struct {
	items  map[string]bindingOp
	next   int
	broken bool
	resets int
}

func (s *bindingSimulated) name() string { return "simulated" }
func (s *bindingSimulated) reset()       { s.items = map[string]bindingOp{}; s.resets++ }

func (s *bindingSimulated) send(o bindingOp, id string) (string, error) {
	if s.broken && o.menu == bindingMenu {
		s.broken = false
		time.Sleep(60 * time.Millisecond)
		return "", errors.New("action timed out")
	}
	switch o.verb {
	case "add":
		if o.menu == "/ipv6/dhcp-server" && o.item["prefix-pool"] == "" && o.item["address-pool"] == "" {
			return "", errors.New("needs a pool")
		}
		for _, i := range s.items {
			if i.menu == o.menu && o.item[KeyName] != "" && i.item[KeyName] == o.item[KeyName] {
				return "", errors.New("already have such name")
			}
		}
		s.next++
		id = fmt.Sprintf("*%X", s.next)
		s.items[id] = o
		return id, nil
	case "remove":
		delete(s.items, id)
		if o.menu == "/ipv6/dhcp-server" {
			for _, i := range s.items {
				if i.menu == bindingMenu && strings.HasPrefix(i.item["address"], "2001:db8:b::") {
					s.broken = true
				}
			}
		}
		return "", nil
	}
	i, item := s.items[id], MikrotikItem{}
	for k, v := range i.item {
		item[k] = v
	}
	for k, v := range o.item {
		item[k] = v
	}
	i.item = item
	s.items[id] = i
	return "", nil
}

func TestBindingShrink(t *testing.T) {
	const silent = 20 * time.Millisecond
	s := &bindingSimulated{items: map[string]bindingOp{}}
	if hung := bindingTries(s, bindingCase{name: "nothing before"}, 3, silent, t.Logf); hung != 0 {
		t.Fatalf("%d of 3 hung without a reason", hung)
	}
	c := bindingCase{name: "all", ops: bindingRound()}
	if hung := bindingTries(s, c, 3, silent, t.Logf); hung != 3 {
		t.Fatalf("%d of 3 hung", hung)
	}
	got := bindingShrink(s, c, 2, time.Now().Add(time.Minute), silent, t.Logf)
	t.Logf("the smallest case:\n%s", bindingList(got.ops))
	// A binding, its address, and one server that comes and goes.
	if len(got.ops) != 4 || len(s.items) != 0 {
		t.Errorf("%d writes left, want 4; %d items left", len(got.ops), len(s.items))
	}
	if hung := bindingTries(s, got, 3, silent, t.Logf); hung != 3 {
		t.Errorf("the smallest case hung %d of 3 times", hung)
	}
}

func TestBindingRound(t *testing.T) {
	added := map[string]bool{}
	for _, o := range bindingRound() {
		if (o.verb == "add") == added[o.ref] {
			t.Errorf("%s: added %v", o, added[o.ref])
		}
		added[o.ref] = o.verb != "remove"
	}
	for ref, there := range added {
		if there {
			t.Errorf("%s stays", ref)
		}
	}
}
