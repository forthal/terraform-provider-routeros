package routeros

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// menuOfResource is the menu of a resource by its name. The path that a resource has decides, as its name does not tell a
// hyphen from a slash: routeros_routing_filter_select_rule is /routing/filter/select-rule. Any other name is taken for
// the path itself. A resource without a menu of its own has nothing to put in an order.
func menuOfResource(name string, resource func(string) *schema.Resource) (string, error) {
	r := resource(name)
	if r == nil || r.Schema[MetaResourcePath] == nil {
		return "/" + strings.ReplaceAll(strings.TrimPrefix(name, "routeros_"), "_", "/"), nil
	}
	path, _ := r.Schema[MetaResourcePath].Default.(string)
	if !strings.HasPrefix(path, "/") || name == "routeros_move_items" {
		return "", fmt.Errorf("the resource %s has no menu with items that can be put in an order: resource_name takes "+
			"one that has, such as routeros_ip_firewall_filter", name)
	}
	return path, nil
}

// moveAtOnce is how many items one move has at most. RouterOS makes a change for each, and turns Safe Mode off, without
// an error, when there are more than 100 in one check. The provider ends a group of writes at safeModeWrites.
const moveAtOnce = safeModeWrites

// moveLocks has a lock for each menu. Two resources for one menu would otherwise move items between the read and the
// move of the other one.
var moveLocks sync.Map

// itemOrder is the order that a configuration asks for: the items of the list one after another, and all of them before
// the anchor, or after it. The anchor itself stays where it is.
type itemOrder struct {
	list   []string
	anchor string
	after  bool
	named  string // the attribute that has the anchor, "" if it is the last element of the sequence
}

// itemMove is one move of RouterOS: the items go, one after another, directly before another one, or to the end of the
// menu if there is none.
type itemMove struct {
	items  []string
	before string
}

func newItemOrder(list []string, before, after string) itemOrder {
	switch {
	case before != "":
		return itemOrder{list: list, anchor: before, named: KeyPlaceBefore}
	case after != "":
		return itemOrder{list: list, anchor: after, after: true, named: KeyPlaceAfter}
	case len(list) == 0:
		return itemOrder{}
	}
	last := len(list) - 1
	return itemOrder{list: list[:last], anchor: list[last]}
}

// all returns the items in the order in which the router has to have them.
func (o itemOrder) all() []string {
	if o.after {
		return append([]string{o.anchor}, o.list...)
	}
	return append(slices.Clone(o.list), o.anchor)
}

// itemPlaces returns the place of each item in its menu.
func itemPlaces(rows []MikrotikItem) map[string]int {
	at := make(map[string]int, len(rows))
	for i, row := range rows {
		if id := row.GetID(Id); id != "" {
			at[id] = i
		}
	}
	return at
}

// refused returns why the items cannot be put in this order. RouterOS would find out halfway: it moves the items before
// one that does not exist, or that is dynamic. And with a destination that does not exist it moves all of them to the
// end of the menu, behind a last rule that drops the rest, without an error (7.24.8, 7.25.3 and 7.26rc4).
func (o itemOrder) refused(menu string, rows []MikrotikItem) error {
	at := itemPlaces(rows)
	what := func(id string) string {
		if id == o.anchor && o.named != "" {
			return o.named
		}
		return "sequence"
	}
	if o.named != "" && slices.Contains(o.list, o.anchor) {
		return fmt.Errorf("%s has the item %s, which is also in the sequence. The items of the sequence are placed next to it, "+
			"so it has to be another one: take it out of the sequence", o.named, o.anchor)
	}
	seen := map[string]bool{}
	for _, id := range o.all() {
		if id == "" && o.anchor == "" && o.named != "" { // In a plan: the anchor is not known yet.
			continue
		}
		if seen[id] {
			return fmt.Errorf("sequence has the item %s twice", id)
		}
		seen[id] = true
		i, ok := at[id]
		if !ok {
			return fmt.Errorf("%s has the item %q, and the menu %s has none with this id. It takes the id of an existing item, "+
				"such as *1A", what(id), id, menu)
		}
		if BoolFromMikrotikJSON(rows[i][KeyDynamic]) {
			return fmt.Errorf("%s has the item %s, which is dynamic: RouterOS made it, does not let it be moved or anything be "+
				"moved before it, and gives it another id when it makes it again. Name an item that is not dynamic", what(id), id)
		}
	}
	return nil
}

// wrong returns what is not in order, or "". Items that are not in the configuration may be anywhere, also in between.
func (o itemOrder) wrong(rows []MikrotikItem) string {
	at, all := itemPlaces(rows), o.all()
	for i, id := range all[1:] {
		if at[id] < at[all[i]] {
			return fmt.Sprintf("%s comes before %s", id, all[i])
		}
	}
	return ""
}

// stays returns which of the items stay where they are: the most that are in order already, with the anchor among them.
// If that can be done in several ways, it is the one in which the fewest items go up past one that is not in the
// configuration, as that can be a rule that drops what a moved one accepts. If that is the same, too, the later ones of
// the list stay.
func (o itemOrder) stays(rows []MikrotikItem) []bool {
	all, at := o.all(), itemPlaces(rows)
	listed := make(map[string]bool, len(all))
	for _, id := range all {
		listed[id] = true
	}
	others := make([]int, len(rows)+1) // how many that are not listed are above a place
	for i, row := range rows {
		others[i+1] = others[i]
		if !listed[row.GetID(Id)] {
			others[i+1]++
		}
	}
	n, anchor := len(all), slices.Index(all, o.anchor)
	place := make([]int, n+1)
	for i, id := range all {
		place[i] = at[id]
	}
	place[n] = len(rows) // the end of the menu, which stays, too

	// The best way to an item that stays: how many stay up to it, how many go up past others, and the one before it.
	type way struct{ stay, past, before int }
	best := make([]way, n+1)
	for i := range best {
		best[i] = way{before: -1}
		if i != anchor && (i < anchor) != (place[i] < place[anchor]) {
			continue // on the wrong side of the anchor: it cannot stay
		}
		past, first := 0, 0
		if i > anchor {
			first = anchor
		}
		for before := i - 1; before >= first; before-- {
			if w := best[before]; w.stay > 0 && place[before] < place[i] &&
				(w.stay+1 > best[i].stay || w.stay+1 == best[i].stay && w.past+past < best[i].past) {
				best[i] = way{w.stay + 1, w.past + past, before}
			}
			if place[before] > place[i] && others[place[before]] > others[place[i]] {
				past++
			}
		}
		if best[i].stay == 0 { // the first that stays
			best[i] = way{1, past, -1}
		}
	}
	stays := make([]bool, n)
	for i := best[n].before; i >= 0; i = best[i].before {
		stays[i] = true
	}
	return stays
}

// moves returns what puts the items in order. RouterOS carries out a move item by item: others see each step, and a
// firewall can work with it for up to a second. So the steps are such that a firewall never has two of the rules in an
// order that is neither the one before nor the one after:
//
//   - As few items as possible are moved, each once, and directly to its new place.
//   - Those that go up go first, the first of the list first. Then those that go down, the last one first. So two items
//     that are in the right order stay so in every step, and two that are not change places once. A new rule that
//     accepts gets before the last drop only after the rules that have to come before it.
func (o itemOrder) moves(rows []MikrotikItem) (moves []itemMove) {
	all, at, stays := o.all(), itemPlaces(rows), o.stays(rows)

	next := make([]string, len(all)) // the next one that stays, by the place in the list
	for i := len(all) - 2; i >= 0; i-- {
		if next[i] = next[i+1]; stays[i+1] {
			next[i] = all[i+1]
		}
	}
	goesUp := func(i int) bool { return next[i] != "" && at[all[i]] > at[next[i]] }
	for i, id := range all {
		if stays[i] || !goesUp(i) {
			continue
		}
		if n := len(moves); n == 0 || moves[n-1].before != next[i] || len(moves[n-1].items) == moveAtOnce {
			moves = append(moves, itemMove{before: next[i]})
		}
		last := &moves[len(moves)-1]
		last.items = append(last.items, id)
	}

	for i, id := range slices.Backward(all) {
		if stays[i] || goesUp(i) {
			continue
		}
		before := ""
		if i+1 < len(all) {
			before = all[i+1]
		} else { // Behind the last that stays: before the next item that is not in the list.
			last := i
			for !stays[last] {
				last--
			}
			for _, row := range rows[at[all[last]]+1:] {
				if !slices.Contains(all, row.GetID(Id)) && !BoolFromMikrotikJSON(row[KeyDynamic]) {
					before = row.GetID(Id)
					break
				}
			}
		}
		moves = append(moves, itemMove{[]string{id}, before})
	}
	return moves
}

// afterMoves returns the ids of a menu after the moves, if nobody else changes it.
func afterMoves(rows []MikrotikItem, moves []itemMove) []string {
	var ids []string
	for _, row := range rows {
		ids = append(ids, row.GetID(Id))
	}
	for _, move := range moves {
		ids = slices.DeleteFunc(ids, func(id string) bool { return slices.Contains(move.items, id) })
		to := slices.Index(ids, move.before)
		if to < 0 {
			to = len(ids)
		}
		ids = slices.Insert(ids, to, move.items...)
	}
	return ids
}

// strays returns what brings back the items that RouterOS has put at the end of the menu, because the item to put them
// before was gone when the move arrived. Something else in the same apply can remove it: with safe_mode the moves wait
// for the group of writes in which that happens. Such an item can be behind a last rule that drops the rest, and still
// be in order, so that no later plan shows it.
//
// want are the ids of the menu as it should be after the moves, rows is the menu as it is. The items go before the next
// one of want that is still there. Without one they go before those that were added at the end meanwhile, as if they had
// been moved before that.
func (o itemOrder) strays(want []string, moves []itemMove, rows []MikrotikItem) (back []itemMove) {
	at := itemPlaces(rows)
	stray := map[string]bool{}
	for _, move := range moves {
		if _, ok := at[move.before]; !ok || stray[move.before] {
			for _, id := range move.items {
				stray[id] = true
			}
		}
	}
	if len(stray) == 0 {
		return nil
	}

	known := make(map[string]bool, len(want))
	for _, id := range want {
		known[id] = true
	}
	last := -1 // of the listed ones that are where they should be
	for _, id := range o.all() {
		if place, ok := at[id]; ok && !stray[id] {
			last = max(last, place)
		}
	}
	before := ""
	for _, row := range rows[last+1:] {
		if !known[row.GetID(Id)] && !BoolFromMikrotikJSON(row[KeyDynamic]) {
			before = row.GetID(Id)
			break
		}
	}
	for _, id := range slices.Backward(want) {
		place, ok := at[id]
		switch {
		case !ok:
		case !stray[id]:
			if !BoolFromMikrotikJSON(rows[place][KeyDynamic]) {
				before = id
			}
		case before != "" && place > at[before]:
			if n := len(back); n == 0 || back[n-1].before != before || len(back[n-1].items) == moveAtOnce {
				back = append(back, itemMove{before: before})
			}
			move := &back[len(back)-1]
			move.items = slices.Insert(move.items, 0, id)
		}
	}
	slices.Reverse(back)
	return back
}

// ResourceMoveItems puts items in an order. resource finds a resource of the provider by its name.
func ResourceMoveItems(resource func(string) *schema.Resource) *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/path"),
		MetaId:           PropId(Id),

		KeyPlaceAfter: {
			Type:     schema.TypeString,
			Optional: true,
			Description: "The ```id``` of the item after which the ```sequence``` is placed. This item itself is not moved, " +
				"and must not be in the ```sequence```.",
			ConflictsWith: []string{KeyPlaceBefore},
		},
		KeyPlaceBefore: {
			Type:     schema.TypeString,
			Optional: true,
			Description: "The ```id``` of the item before which the ```sequence``` is placed, such as a last rule that drops " +
				"the rest. This item itself is not moved, and must not be in the ```sequence```.",
			ConflictsWith: []string{KeyPlaceAfter},
		},
		"resource_name": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Resource name in the notation ```routeros_ip_firewall_filter```.",
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^routeros(_\w+)+$`), ""),
			AtLeastOneOf: []string{"resource_name", "resource_path"},
		},
		"resource_path": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "URL path of the resource in the notation ```/ip/firewall/filter```.",
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^(/\w+(-\w+)*)+$`), ""),
			AtLeastOneOf: []string{"resource_name", "resource_path"},
		},
		"sequence": {
			Type:     schema.TypeList,
			Required: true,
			Description: "List identifiers in the required sequence. Without ```place_before``` and ```place_after``` " +
				"the last element is the one that stays where it is, and the others are placed before it; with fewer " +
				"than two elements there is then nothing to move. An item cannot be in it twice.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
		},
	}
	// resPath is the menu path of the rules: resource_path, or that of resource_name. The API needs
	// the leading slash ("/ip/firewall/mangle/move"); without it the router answers "no such command prefix".
	resPath := func(d interface {
		Get(string) any
		GetOk(string) (any, bool)
	}) (string, error) {
		if path, ok := d.GetOk("resource_path"); ok {
			return path.(string), nil
		}
		return menuOfResource(d.Get("resource_name").(string), resource)
	}

	readMenu := func(ctx context.Context, path string, m any) ([]MikrotikItem, error) {
		res, err := ReadItems(nil, path, m.(Client))
		if err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgGet, err))
			return nil, fmt.Errorf("reading the items of the menu %s: %w", path, err)
		}
		return *res, nil
	}

	order := func(d *schema.ResourceData) itemOrder {
		var list []string
		for _, v := range d.Get("sequence").([]any) {
			id, _ := v.(string) // an empty text is a nil
			list = append(list, id)
		}
		return newItemOrder(list, d.Get(KeyPlaceBefore).(string), d.Get(KeyPlaceAfter).(string))
	}

	// store writes the order of the router into the state: the items of the sequence as the router has them, without
	// those that are gone, and no anchor if they are not where it says. The plan then shows what the apply will do.
	store := func(d *schema.ResourceData, path string, rows []MikrotikItem) diag.Diagnostics {
		o, at := order(d), itemPlaces(rows)
		conf := map[string]bool{}
		for _, v := range d.Get("sequence").([]any) {
			id, _ := v.(string)
			conf[id] = true
		}
		// An empty table is not a missing resource: the sequence is then empty, which is a diff only if the
		// configuration lists rules.
		var list []string
		for _, row := range rows {
			if id := row.GetID(Id); id != "" && conf[id] {
				list = append(list, id)
			}
		}
		if err := d.Set("sequence", list); err != nil {
			return diag.FromErr(err)
		}
		if o.named == "" {
			return nil
		}

		var why string
		if place, ok := at[o.anchor]; !ok {
			why = fmt.Sprintf("the router has no item %s any more", o.anchor)
		} else if off := slices.DeleteFunc(slices.Clone(list), func(id string) bool { return id == o.anchor || (at[id] > place) == o.after }); len(off) > 0 {
			why = fmt.Sprintf("on the router %s is on the other side of %s", strings.Join(off, ", "), o.anchor)
		}
		if why == "" {
			return nil
		}
		if err := d.Set(o.named, ""); err != nil {
			return diag.FromErr(err)
		}
		return diag.Diagnostics{{
			Severity: diag.Warning,
			Summary:  "The items are not where " + o.named + " places them",
			Detail: fmt.Sprintf("In the menu %s %s. It has changed since the last apply. The plan shows it as a new "+
				"value of %s.", path, why, o.named),
			AttributePath: cty.GetAttrPath(o.named),
		}}
	}

	resRead := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		path, err := resPath(d)
		if err != nil {
			return diag.FromErr(err)
		}
		rows, err := readMenu(ctx, path, m)
		if err != nil {
			return diag.FromErr(err)
		}
		return store(d, path, rows)
	}

	resCreateUpdate := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		// The state must not have an order that the router does not have.
		fail := func(err error) diag.Diagnostics {
			d.Partial(true)
			return diag.FromErr(err)
		}
		path, err := resPath(d)
		if err != nil {
			return fail(err)
		}
		lock, _ := moveLocks.LoadOrStore(path, &sync.Mutex{})
		lock.(*sync.Mutex).Lock()
		defer lock.(*sync.Mutex).Unlock()

		rows, err := readMenu(ctx, path, m)
		if err != nil {
			return fail(err)
		}
		o, id := order(d), strings.ReplaceAll(strings.TrimLeft(path, "/"), "/", ".")

		// A sequence built from a list of rules that can be empty or hold one rule (upstream issue #854) leaves nothing
		// to move. This is a warning rather than an error that would break such configs.
		if len(o.list) == 0 {
			if o.named != "" {
				if err := o.refused(path, rows); err != nil {
					return fail(err)
				}
			}
			detail := "The sequence has no elements."
			if o.named == "" {
				detail = fmt.Sprintf("The sequence has %d element(s); at least two are needed to move rules "+
					"(the last one is the destination), or one with %s or %s.", len(d.Get("sequence").([]any)), KeyPlaceBefore, KeyPlaceAfter)
			}
			d.SetId(id)
			return append(store(d, path, rows), diag.Diagnostic{
				Severity:      diag.Warning,
				Summary:       "Nothing to move",
				Detail:        detail,
				AttributePath: cty.GetAttrPath("sequence"),
			})
		}

		if err := o.refused(path, rows); err != nil {
			return fail(fmt.Errorf("nothing was moved in the menu %s: %w", path, err))
		}
		send := func(moves []itemMove) error {
			url := &URL{Path: path}
			if m.(Client).GetTransport() == TransportREST {
				url.Path += "/move"
			}
			items := make([]MikrotikItem, len(moves))
			for i, move := range moves {
				items[i] = MikrotikItem{"numbers": strings.Join(move.items, ",")}
				if move.before != "" {
					items[i]["destination"] = move.before
				}
			}
			made, err := sendInOrder(m.(Client), crudMove, url, items)
			if err != nil {
				ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPut, err))
				return fmt.Errorf("(move %d of %d): %w", made+1, len(moves), err)
			}
			return nil
		}
		moves := o.moves(rows)
		if want := afterMoves(rows, moves); len(moves) > 0 {
			failed := send(moves)
			if failed != nil {
				failed = fmt.Errorf("moving items in the menu %s %w", path, failed)
			}
			if rows, err = readMenu(ctx, path, m); err != nil {
				if failed != nil {
					return fail(failed)
				}
				return fail(fmt.Errorf("the items were moved, but it is not known whether they are in order: %w", err))
			}
			// Also after an error: some items can be moved. It ends, as each time an item of the menu is gone.
			for moves = o.strays(want, moves, rows); len(moves) > 0; moves = o.strays(want, moves, rows) {
				if err := send(moves); err != nil {
					var ids []string
					for _, move := range moves {
						ids = append(ids, move.items...)
					}
					return fail(errors.Join(failed, fmt.Errorf("in the menu %s the item to move others before was removed meanwhile, "+
						"so RouterOS has put %s at the end of the menu. Moving them back failed %w. A later plan may not show it: "+
						"look at the order on the router", path, strings.Join(ids, ", "), err)))
				}
				if rows, err = readMenu(ctx, path, m); err != nil {
					return fail(errors.Join(failed, fmt.Errorf("the items were moved, but it is not known whether they are in order: %w", err)))
				}
			}
			if failed != nil {
				return fail(failed)
			}
			why := o.wrong(rows)
			if err := o.refused(path, rows); err != nil {
				why = err.Error()
			}
			if why != "" {
				return fail(fmt.Errorf("the items were moved, but the menu %s does not have the order of the configuration: %s. "+
					"Something else changes the menu at the same time. The next apply tries again", path, why))
			}
		}

		d.SetId(id)
		return store(d, path, rows)
	}

	// checkAnchor refuses in the plan what the apply would refuse. Without an anchor of its own the plan stays as it was
	// before there was one.
	checkAnchor := func(ctx context.Context, d *schema.ResourceDiff, path string, m any) error {
		config := d.GetRawConfig()
		if config.IsNull() || !config.IsKnown() {
			return nil
		}
		for _, name := range []string{KeyPlaceBefore, KeyPlaceAfter} {
			if v := config.GetAttr(name); v.IsKnown() && !v.IsNull() && v.AsString() == "" {
				return fmt.Errorf("%s is an empty text, which names no item. Leave it out, or set it to null, to place the "+
					"sequence before its last element", name)
			}
		}
		if d.Id() != "" && len(d.GetChangedKeysPrefix("")) == 0 {
			return nil
		}
		known := func(v cty.Value) string {
			if v.IsNull() || !v.IsKnown() {
				return ""
			}
			return v.AsString()
		}
		var list []string // without the items that are not known yet
		if sequence := config.GetAttr("sequence"); sequence.IsKnown() && !sequence.IsNull() {
			for _, v := range sequence.AsValueSlice() {
				if id := known(v); id != "" {
					list = append(list, id)
				}
			}
		}
		o := itemOrder{list: list}
		for _, name := range []string{KeyPlaceBefore, KeyPlaceAfter} {
			if v := config.GetAttr(name); !v.IsNull() && (!v.IsKnown() || known(v) != "") {
				o.named, o.anchor, o.after = name, known(v), name == KeyPlaceAfter
			}
		}
		c, ok := m.(Client)
		if o.named == "" || !ok { // The provider is not configured yet, so there is no router to ask.
			return nil
		}
		rows, err := readMenu(ctx, path, c)
		if err != nil {
			return err
		}
		return o.refused(path, rows)
	}

	return &schema.Resource{
		Description: `Puts items of a menu whose order matters, such as firewall rules, in the order of a list, and shows in
the plan when the router has another one.

- **What is moved.** Only the listed items, and only those that are out of order. The others are left alone and keep
  their order. They may also be between the listed ones: that is no difference.
- **Where to.** ` + "`place_before`" + ` puts the list before an item that is not in it, ` + "`place_after`" + ` behind one. Without
  either, the last element of the list stays where it is, and the others go before it. When Terraform replaces the item
  that is named there, the new one is at the end of the menu: with ` + "`place_after`" + ` the list follows it there, also behind
  a last rule that drops the rest. So use ` + "`place_before`" + ` with that last rule where you can.
- **One list for rules that depend on each other.** Do not name an item of another ` + "`routeros_move_items`" + ` in ` + "`place_before`" + `
  or ` + "`place_after`" + `: Terraform puts both lists in order in any sequence, so that item can move away again, and a second apply
  is needed. Put the items in one list instead.
- **What a plan shows.** Terraform reads the order from the router. If somebody has moved a listed item, the plan shows
  the other order, or ` + "`place_before`" + ` or ` + "`place_after`" + ` as a new value, and the apply moves it back.
- **What an apply checks.** Before it moves anything: that all items exist and none is dynamic. RouterOS would move the
  list to the end of the menu, behind a last rule that drops the rest, if the item to place it before does not exist.
  Afterwards: that the router has the order of the configuration. If not, the apply fails. If the item that others are
  moved before is removed at that moment, RouterOS puts them at the end of the menu, and the apply moves them back.
- **While it moves.** RouterOS moves one item after another, and the firewall may use the rules in between. As few items
  as possible are moved, each once and directly to its place: first those that go up, the first of the list first, then
  those that go down, the last of the list first. Two items that are in the right order stay so all the time. So a new
  rule that accepts something is never ahead of a listed rule that has to come before it. If there is a choice, fewer
  items go up past one that is not listed.
- **With ` + "`safe_mode`" + `** the moves are checked and undone like any other change, and up to about 50 items share a check. A longer
  list can stay partly in order after an error; the next apply goes on from there.

Destroying the resource moves nothing. There is no import: creating it for items that are in order already changes
nothing on the router.`,
		CreateContext: resCreateUpdate,
		ReadContext:   resRead,
		UpdateContext: resCreateUpdate,
		DeleteContext: DefaultSystemDelete(resSchema),
		CustomizeDiff: func(ctx context.Context, d *schema.ResourceDiff, m any) error {
			if !d.NewValueKnown("resource_name") || !d.NewValueKnown("resource_path") {
				return nil
			}
			path, err := resPath(d)
			if err != nil {
				return err
			}
			return checkAnchor(ctx, d, path, m)
		},

		Schema: resSchema,
	}
}
