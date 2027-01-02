package routeros

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// What a removed line sets disabled to is what RouterOS shows for a new item, and that is measured here: in each test that
// adds an item without disabled to a router, the provider reads the item at once, and compares it with
// tools/schema_changes/new_items.txt. An answer that is another one, or is not there, fails the test with the line to
// write. The probe does not measure this, as it would turn items on in every menu.
//
// Many menus show disabled only for an item that somebody has turned on or off. There, get tells what a new one has.

const newItemsFile = "../tools/schema_changes/new_items.txt"

// newItemsSeen has the answers of the file, and what it lacks.
type newItemsSeen struct {
	mu       sync.Mutex
	menus    map[string]bool            // those of the resources with a disabled whose removal a plan would hide
	file     map[string]map[string]bool // the answers by menu
	reported map[string]bool
	wrong    []string
}

func readNewItems(text string) *newItemsSeen {
	s := &newItemsSeen{menus: map[string]bool{}, file: map[string]map[string]bool{}, reported: map[string]bool{}}
	for line := range strings.Lines(text) {
		words := strings.Fields(line)
		if len(words) == 0 || words[0] == "#" {
			continue
		}
		answers := map[string]bool{}
		for _, word := range words[1:] {
			_, shown, _ := strings.Cut(word, "=")
			answers[shown] = true
		}
		s.file[words[0]] = answers
	}
	for _, r := range Provider().ResourcesMap {
		if attr := r.Schema[KeyDisabled]; attr != nil && attr.Type == schema.TypeBool && r.Schema[MetaResourcePath] != nil &&
			slices.Contains(hiddenWhenLeftOut(r.Schema), KeyDisabled) {
			s.menus[r.Schema[MetaResourcePath].Default.(string)] = true
		}
	}
	return s
}

var newItemsOfFile = sync.OnceValues(func() (*newItemsSeen, error) {
	b, err := os.ReadFile(newItemsFile)
	return readNewItems(string(b)), err
})

// seesNewItems has a provider compare the new items, where there is a router. A difference is an error the next time that
// Terraform starts the provider, which is before the end of each step, so the item is in the state and a destroy removes it.
// With Safe Mode it compares nothing: the provider and its tests look for that client.
func seesNewItems(p *schema.Provider) *schema.Provider {
	if os.Getenv("TF_ACC") == "" {
		return p
	}
	before := p.ConfigureContextFunc
	p.ConfigureContextFunc = func(ctx context.Context, d *schema.ResourceData) (any, diag.Diagnostics) {
		seen, err := newItemsOfFile()
		if err == nil {
			err = seen.difference()
		}
		if err != nil {
			return nil, diag.FromErr(err)
		}
		meta, diags := before(ctx, d)
		if meta == nil || usesSafeMode(meta) {
			return meta, diags
		}
		switch c := meta.(type) {
		case *bulkReadClient:
			c.Client = newItemsClient{c.Client, seen}
		case Client:
			meta = newItemsClient{c, seen}
		}
		return meta, diags
	}
	return p
}

// testSeesNewItems has a client compare them for a test that adds items itself.
func testSeesNewItems(t *testing.T, c Client) Client {
	t.Helper()
	if os.Getenv("TF_ACC") == "" || usesSafeMode(c) {
		return c
	}
	seen, err := newItemsOfFile()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := seen.difference(); err != nil {
			t.Error(err)
		}
	})
	return newItemsClient{c, seen}
}

type newItemsClient struct {
	Client
	seen *newItemsSeen
}

// under is for usesSafeMode and testPlainClient.
func (c newItemsClient) under() Client { return c.Client }

func (c newItemsClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result any) error {
	_, sent := item[KeyDisabled]
	if err := c.Client.SendRequest(method, url, item, result); err != nil {
		return err
	}
	created, ok := result.(*MikrotikItem)
	if method != crudCreate || sent || !ok || !c.seen.menus[url.Path] {
		return nil
	}
	id := cmp.Or((*created)["ret"], (*created)[".id"])
	items, err := ReadItems(&ItemId{Id, id}, url.Path, c.Client)
	if id == "" || err != nil || len(*items) != 1 {
		return nil // The provider reads it, too, and says what is wrong.
	}
	// An item that RouterOS has made is no new one.
	if it := (*items)[0]; !BoolFromMikrotikJSON(it["dynamic"]) && !BoolFromMikrotikJSON(it["default"]) && !BoolFromMikrotikJSON(it["builtin"]) {
		shown, ok := it[KeyDisabled]
		if !ok {
			shown = "-/" + c.get(url.Path, id)
		}
		c.seen.add(url.Path, shown)
	}
	return nil
}

// get asks for disabled alone. RouterOS then also answers for a flag that print leaves out.
func (c newItemsClient) get(path, id string) string {
	answer := MikrotikItem{}
	var err error
	switch plain := testPlainClient(c).(type) {
	case *ApiClient:
		reply, e := plain.run([]string{path + "/get", "=.id=" + id, "=value-name=" + KeyDisabled})
		if err = e; err == nil {
			answer = reply.Done.Map
		}
	default:
		err = plain.SendRequest(crudPost, &URL{Path: path + "/get"}, MikrotikItem{".id": id, "value-name": KeyDisabled}, &answer)
	}
	if err != nil {
		return fmt.Sprintf("(%v)", err)
	}
	return map[string]string{"yes": "true", "no": "false"}[answer["ret"]] + map[string]string{"true": "true", "false": "false"}[answer["ret"]]
}

// add compares what RouterOS shows for a new item. One that it does not use is not off: that is inactive or invalid.
func (s *newItemsSeen) add(path, shown string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answers := s.file[path]
	if s.reported[path] || answers[shown] && len(answers) == 1 {
		return
	}
	s.reported[path] = true
	s.wrong = append(s.wrong, fmt.Sprintf("%s %s=%s, and not %s", path, RouterOSVersion, shown,
		cmp.Or(strings.Join(slices.Sorted(maps.Keys(answers)), " or "), "nothing")))
}

// difference is the error about what is wrong in the file, once.
func (s *newItemsSeen) difference() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.wrong) == 0 {
		return nil
	}
	wrong := s.wrong
	s.wrong = nil
	return fmt.Errorf("a new item has another disabled than tools/schema_changes/new_items.txt says. Write what RouterOS shows, then run make generate and make docs: %s",
		strings.Join(wrong, "; "))
}

// The client compares each item that is added without disabled, and nothing else.
func TestNewItemsClient(t *testing.T) {
	const file = "# A comment.\n/interface/vlan 7.24.8=false 7.25.3=false\n/ip/route 7.24.8=-/false 7.25.3=-/false\n/interface/gre 7.24.8=false 7.25.3=true\n"
	vlan, route := "/interface/vlan", "/ip/route"
	for _, tt := range []struct {
		name   string
		method crudMethod
		path   string
		sent   MikrotikItem
		shows  MikrotikItem
		get    string
		want   string
	}{
		{"on", crudCreate, vlan, nil, MikrotikItem{"disabled": "false"}, "", ""},
		{"on, and not used", crudCreate, vlan, nil, MikrotikItem{"disabled": "false", "invalid": "true", "inactive": "true"}, "", ""},
		{"off", crudCreate, vlan, nil, MikrotikItem{"disabled": "true"}, "", "=true, and not false"},
		{"no flag", crudCreate, vlan, nil, nil, "false", "=-/false, and not false"},
		{"dynamic", crudCreate, vlan, nil, MikrotikItem{"disabled": "true", "dynamic": "true"}, "", ""},
		{"default", crudCreate, vlan, nil, MikrotikItem{"disabled": "true", "default": "true"}, "", ""},
		{"with a line", crudCreate, vlan, MikrotikItem{"disabled": "yes"}, MikrotikItem{"disabled": "true"}, "", ""},
		{"a change", crudUpdate, vlan, MikrotikItem{"mtu": "1400"}, MikrotikItem{"disabled": "true"}, "", ""},
		{"no flag, and on", crudCreate, route, nil, nil, "false", ""},
		{"no flag, and no, as the API says it", crudCreate, route, nil, nil, "no", ""},
		{"no flag, and off", crudCreate, route, nil, nil, "true", "=-/true, and not -/false"},
		{"no flag, and nothing else", crudCreate, route, nil, nil, "", "=-/, and not -/false"},
		{"two answers", crudCreate, "/interface/gre", nil, MikrotikItem{"disabled": "true"}, "", "=true, and not false or true"},
		{"no line in the file", crudCreate, "/ip/vrf", nil, MikrotikItem{"disabled": "false"}, "", "=false, and not nothing"},
		{"no disabled in the resource", crudCreate, "/ip/pool", nil, nil, "", ""},
	} {
		s := readNewItems(file)
		c := newItemsClient{shownClient{item: tt.shows, get: tt.get}, s}
		for range 2 {
			if err := c.SendRequest(tt.method, &URL{Path: tt.path}, tt.sent, &MikrotikItem{}); err != nil {
				t.Fatal(err)
			}
		}
		err := s.difference()
		if (err != nil) != (tt.want != "") || err != nil && (!strings.Contains(err.Error(), ": "+tt.path+" ") || !strings.HasSuffix(err.Error(), tt.want)) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
		if err := s.difference(); err != nil {
			t.Errorf("%s: twice: %v", tt.name, err)
		}
	}
}

// shownClient has one item, over REST.
type shownClient struct {
	Client
	item MikrotikItem
	get  string
}

func (shownClient) GetTransport() TransportType { return TransportREST }

func (c shownClient) SendRequest(method crudMethod, url *URL, _ MikrotikItem, result any) error {
	switch method {
	case crudCreate:
		(*result.(*MikrotikItem))[".id"] = "*7"
	case crudRead:
		item := MikrotikItem{".id": "*7"}
		maps.Copy(item, c.item)
		*result.(*[]MikrotikItem) = []MikrotikItem{item}
	case crudPost:
		if !strings.HasSuffix(url.Path, "/get") {
			return fmt.Errorf("%s", url.Path)
		}
		(*result.(*MikrotikItem))["ret"] = c.get
	}
	return nil
}
