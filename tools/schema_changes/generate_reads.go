package main

import (
	"fmt"
	"maps"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// What the generator makes of the values that RouterOS shows after a write (reads/, and
// lists/ for those of the list probe), and of an item that was removed while in use.

// wroteRead is a value written, and what RouterOS showed after it.
type wroteRead struct{ written, shown string }

// readsOf are the values that somebody may write to an argument, of every release.
func (f *facts) readsOf(menu, arg string) []wroteRead {
	_, syntax := f.typeOf(menu, arg)
	var samples []string
	if line, ok := samplesFor(f.samples, menu, arg); ok {
		samples = line.values
	}
	var out []wroteRead
	add := func(written, shown string) {
		if r := (wroteRead{written, shown}); meant(arg, syntax, samples, written) && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	for _, v := range slices.Sorted(maps.Keys(f.probes)) {
		for i, shown := range f.probes[v].Args[menu+" "+arg].Read {
			add(f.probes[v].Args[menu+" "+arg].Values[i], shown)
		}
	}
	for _, v := range slices.Sorted(maps.Keys(f.reads)) {
		a := f.reads[v][menu+" "+arg]
		for _, written := range slices.Sorted(maps.Keys(a.shown)) {
			add(written, a.shown[written])
		}
	}
	return out
}

// meant tells whether a value is one for the argument by the syntax. The probe also writes
// others, to find what clears it: RouterOS takes no for the name of an interface as none.
func meant(arg string, syntax argSyntax, samples []string, v string) bool {
	t := classify(arg, syntax)
	n, err := strconv.ParseInt(v, 10, 64)
	switch {
	case t.Bool:
		return v == "yes" || v == "no"
	case slices.Contains(samples, v), slices.Contains(t.Words, v), slices.Contains(firstPart(syntax).Words, v), slices.Contains(sampleValues(arg, syntax), v):
		return true
	case t.Unknown, t.String:
		return v != "yes" && v != "no"
	case err == nil && slices.ContainsFunc(append(t.Ints, firstPart(syntax).Ints...), func(r intRange) bool { return r.Min <= n && n <= r.Max }):
		return true
	case t.Time:
		_, err := routeros.ParseDuration(v, time.Second)
		return err == nil
	case len(addressQuestions(arg, syntax)) > 0:
		_, err1 := netip.ParseAddr(v)
		_, err2 := netip.ParsePrefix(v)
		return err1 == nil || err2 == nil
	}
	return (t.Names || t.Other) && !slices.Contains(clearOthers, v) && !slices.Contains(clearWays, v)
}

// reOptionalRest is a value that may end after its first part: [!]Type[:Code].
var reOptionalRest = regexp.MustCompile(`^(?:\[!\])?(\w+)(?:\[[^\[\]]*\])+$`)

// firstPart is the type of such a first part, which is a value of its own, and no type
// for any other syntax.
func firstPart(a argSyntax) rosType {
	if len(a.Syntax) == 0 {
		return rosType{}
	}
	m := reOptionalRest.FindStringSubmatch(strings.TrimSpace(a.Syntax[0].Text))
	if m == nil {
		return rosType{}
	}
	var part argSyntax
	for _, n := range a.Syntax[1:] {
		if n.Nested == 1 && len(part.Syntax) > 0 {
			break
		}
		if n.Nested == 1 && n.Symbol == m[1] || len(part.Syntax) > 0 {
			n.Nested--
			part.Syntax = append(part.Syntax, n)
		}
	}
	return classify(m[1], part)
}

// comparisons are those of the standard that can be asked. Of another one, by hand or
// from the matchers, the tests of the resource tell whether it is right.
func comparisons() map[string]schema.SchemaDiffSuppressFunc {
	out := map[string]schema.SchemaDiffSuppressFunc{"TimeEqual": routeros.TimeEqual, "HexEqual": routeros.HexEqual, "MacAddressEqual": routeros.MacAddressEqual}
	for _, r := range routeros.AddressComparisons() {
		if r.Go != "" {
			out[r.Go] = func(_, old, new string, _ *schema.ResourceData) bool { return r.Equal(old, new) }
		}
	}
	return out
}

// same tells whether the plan is empty after such a read. compare is the comparison of the
// standard, "" without one.
func (r wroteRead) same(kind, compare string) bool {
	shown := r.shown
	if shown == readAbsent {
		shown = ""
	}
	switch kind {
	case "Bool":
		return shown != "" && yesNo(shown) == yesNo(r.written) || shown == "" && yesNo(r.written) == "no"
	case "Int":
		a, err1 := strconv.Atoi(r.written)
		b, err2 := strconv.Atoi(shown)
		return shown == "" && err1 == nil && a == 0 || err1 == nil && err2 == nil && a == b
	}
	if shown == r.written || shown != "" && yesNo(shown) == yesNo(r.written) {
		return true
	}
	equal, known := comparisons()[compare]
	if !known {
		return compare != "" && shown != ""
	}
	res := &schema.Resource{Schema: map[string]*schema.Schema{"x": {Type: schema.TypeString, Optional: true, DiffSuppressFunc: equal}}}
	return diffSuppressed(res, "x", res.Schema["x"], shown, r.written)
}

// added is the part that RouterOS shows behind the value as it was written: :0 of 0:0 for
// 0, and "" where it shows another form of the value (1m for 60s, 5s for 5).
func (r wroteRead) added() string {
	rest, ok := strings.CutPrefix(r.shown, r.written)
	if !ok || r.written == "" || rest == "" || !strings.ContainsAny(rest[:1], ":/,;-@%") {
		return ""
	}
	return rest
}

// askLater are the arguments where a part was added before the probe asked a new item for
// it. The next run answers, and then the entry goes (TestAskLater).
var askLater = map[string]string{
	"/ipv6/firewall/raw icmp-options": "TestAccIcmpOptionsQuestions has asked: a new rule keeps the type as it is",
	"/ipv6/firewall/raw headers":      "a new rule without a mode reads back without one (7.25.3), and nobody has asked for none",
}

// takesItems tells whether a menu can get a new item.
func (f *facts) takesItems(menu string) bool {
	info, ok := f.info(menu)
	return ok && info.has("add")
}

// onNewItem is what a new item shows that was added with the value, of every release.
func (f *facts) onNewItem(menu, arg, written string) (shown []string) {
	for _, v := range slices.Sorted(maps.Keys(f.reads)) {
		if now, ok := f.reads[v][menu+" "+arg].fresh[written]; ok && !slices.Contains(shown, now) {
			shown = append(shown, now)
		}
	}
	return shown
}

// newItemSays is what the new items tell of the part that RouterOS added.
func newItemSays(r wroteRead, asked []string) string {
	switch {
	case len(asked) == 0:
		return ". The probe writes over another value, and the part can be of that one"
	case slices.Equal(asked, []string{r.written}):
		return fmt.Sprintf(". A new item keeps %s as it is, so the part is of the value before, and an update does not take it away", r.written)
	case slices.Equal(asked, []string{r.shown}):
		return ", also on a new item"
	}
	return ". A new item shows " + strings.Join(asked, " or ")
}

// changedBy are the settings whose write alone changes an argument, with what it shows then.
func (f *facts) changedBy(menu, arg string) (out []string) {
	for _, v := range slices.Sorted(maps.Keys(f.reads)) {
		by := f.reads[v][menu+" "+arg].by
		for _, other := range slices.Sorted(maps.Keys(by)) {
			if text := fmt.Sprintf("%s (then %s)", other, by[other]); other != byAny && other != byNot && !slices.Contains(out, text) {
				out = append(out, text)
			}
		}
	}
	return out
}

// askOthersLater are the menus with settings that were measured before the probe asked for
// that. The next run answers, and then the entry goes (TestAskOthersLater).
var askOthersLater = map[string]string{
	"/ipv6/nd/prefix/default": "measured before the question was there",
	"/ipv6/nd/settings":       "measured before the question was there",
}

// notChangedBy tells why nobody knows whether a write of another setting changes an argument,
// or a write of this one another, and "" where a release has the answer. An argument without
// a word about it was not asked: only by@* says that nothing is lost. A menu that nobody has
// measured, or that has items, is not meant here.
func (f *facts) notChangedBy(menu, arg string) string {
	info, _ := f.info(menu)
	if !info.has("set") || info.has("add") || info.has("find") || len(f.arguments(menu)) < 2 || askOthersLater[menu] != "" {
		return ""
	}
	measured, why := false, ""
	for _, v := range slices.Sorted(maps.Keys(f.reads)) {
		for key := range f.reads[v] {
			measured = measured || strings.HasPrefix(key, menu+" ")
		}
		by := f.reads[v][menu+" "+arg].by
		if reason, not := by[byNot]; not {
			why = reason
		} else if len(by) > 0 {
			return ""
		}
	}
	if measured && why == "" {
		return "the probe says nothing about it"
	}
	return why
}

// betweenSettings are the questions about a write of one setting and the value of another.
// They are about the menu, so also an attribute that resources share has to answer them.
func (f *facts) betweenSettings(own *ownPart, name, arg string) (gaps []string, idle []string) {
	reasons := own.Attributes[name].Reads
	by, not := f.changedBy(own.Menu, arg), f.notChangedBy(own.Menu, arg)
	change, nobody := byMark+byAny, byMark+byNot
	if len(by) > 0 && reasons[change] == "" {
		gaps = append(gaps, fmt.Sprintf("reads: RouterOS changes this when another setting is written without it: %s. "+
			"Then a change of the other one takes the value of the router away where the configuration leaves this out, and no plan shows it. "+
			"Say under reads, for %s, what the resource does about it", strings.Join(by, ", "), change))
	}
	if not != "" && reasons[nobody] == "" {
		protective := ""
		if routeros.Protects(own.Menu, name) {
			protective = "It protects the router, and a value that is lost without a word opens it. "
		}
		gaps = append(gaps, fmt.Sprintf("reads: nobody has asked whether a write of another setting changes this one, or a write of this one another: %s. "+
			"%sRun the probe, with two values in samples.txt that it can write; or say under reads, for %s, how you know, or what the resource does about it", not, protective, nobody))
	}
	if len(by) == 0 && reasons[change] != "" {
		idle = append(idle, change)
	}
	if not == "" && reasons[nobody] != "" {
		idle = append(idle, nobody)
	}
	return gaps, idle
}

func (r wroteRead) String() string {
	if r.shown == readAbsent || r.shown == "" {
		return fmt.Sprintf("RouterOS takes %s, and shows no value then", r.written)
	}
	return fmt.Sprintf("RouterOS reads %s back as %s", r.written, r.shown)
}

// otherwise are the reads that make a change in every plan, each with what is missing, and
// the values of reads of the own part that are for none.
func (f *facts) otherwise(own *ownPart, name, arg, kind, compare string, ownCompare bool) (gaps []string, idle []string) {
	reasons := own.Attributes[name].Reads
	used := map[string]bool{}
	for _, r := range f.readsOf(own.Menu, arg) {
		gone := r.shown == readAbsent || r.shown == ""
		added := r.added()
		if gone && own.NotShown[name] != "" || r.same(kind, compare) || ownCompare && !gone && added == "" {
			continue
		}
		used[r.written] = true
		asked := f.onNewItem(own.Menu, arg, r.written)
		if added != "" && len(asked) == 0 && f.takesItems(own.Menu) && askLater[own.Menu+" "+arg] == "" {
			gaps = append(gaps, fmt.Sprintf("reads: %s, with %s added, and nobody has asked a new item: the probe wrote it over another value, and the part can be of that one. "+
				"Run the probe (new@%s in reads/) before anybody says what it means, also in reads or with a comparison", r, added, r.written))
			continue
		}
		if reasons[r.written] != "" {
			continue
		}
		if gone {
			gaps = append(gaps, fmt.Sprintf("reads: %s: a ValidateFunc in own that refuses it, or a comparison with no value, and why under reads; or not_shown, if it never shows one", r))
			continue
		}
		if added != "" {
			gaps = append(gaps, fmt.Sprintf("reads: %s, with %s added%s. What does the value mean without it? "+
				"A comparison would hide that the item does something else than the configuration says: a ValidateFunc in own that asks for the part, "+
				"an update that writes it (sendFull), or why it means the same under reads", r, added, newItemSays(r, asked)))
			continue
		}
		gaps = append(gaps, fmt.Sprintf("DiffSuppressFunc: %s: a comparison in own; or a ValidateFunc in own that refuses it, and why under reads", r))
	}
	for _, v := range slices.Sorted(maps.Keys(reasons)) {
		if !used[v] && !strings.HasPrefix(v, byMark) { // betweenSettings
			idle = append(idle, v)
		}
	}
	return gaps, idle
}

// checkSpelled asks for the test of a comparison by hand: the values of the test as
// RouterOS shows them, and one as it is written, where the plan has to be empty.
func (f *facts) checkSpelled(g *generated, plan map[string]testPair) []error {
	var errs []error
	for _, a := range g.attributes {
		own := g.own.Attributes[a.name]
		_, compares := own.sets("DiffSuppressFunc")
		if _, planned := plan[a.name]; !planned || !compares || g.own.Existing || a.kind != "String" {
			continue
		}
		for _, r := range f.readsOf(g.own.Menu, a.arg) {
			if r.shown == readAbsent || r.shown == "" || r.same(a.kind, "") {
				continue
			}
			if _, ok := g.own.Test.Spelled[a.name]; !ok {
				errs = append(errs, fmt.Errorf("%s: gap: test.spelled: %s: %s: the second of test.values as RouterOS shows it, and here as somebody writes it",
					g.own.Resource, a.name, r))
				break
			}
			if v := plan[a.name].values; slices.Contains(v[:], strconv.Quote(r.written)) {
				errs = append(errs, fmt.Errorf("%s: test.values: %s: %s: write what it shows, and the other form in test.spelled", g.own.Resource, a.name, r))
				break
			}
		}
	}
	return errs
}

// namesNothing are the arguments where a new item without them has *0, or another number:
// it names no item, and RouterOS may not even remove such an item (/ipv6/nd/proxy).
func (f *facts) namesNothing(menu string) map[string]string {
	out := map[string]string{}
	args := f.arguments(menu)
	for _, v := range slices.Sorted(maps.Keys(f.probes)) {
		for arg, value := range f.probes[v].Menus[menu].Values {
			if _, ok := args[arg]; ok && reNoItem.MatchString(value.Value) {
				out[arg] = value.Value
			}
		}
	}
	return out
}

// usedAnswer is what the probe saw when it removed an item that the argument named.
type usedAnswer struct{ menu, shown string }

// usedOf joins the releases, which have to agree. why is what kept the probe from asking.
func (f *facts) usedOf(menu, arg string) (answer usedAnswer, why string, err error) {
	for _, v := range slices.Sorted(maps.Keys(f.reads)) {
		a := f.reads[v][menu+" "+arg]
		if _, text, ok := strings.Cut(a.why, noUseOf); ok { // The last question of those with a reason.
			why = text
		}
		for _, of := range slices.Sorted(maps.Keys(a.gone)) {
			next := usedAnswer{of, a.gone[of]}
			if answer.menu != "" && answer != next {
				return usedAnswer{}, "", fmt.Errorf("RouterOS %s: %s after the removal of an item of %s, and %s of %s on another release", v, next.shown, of, answer.shown, answer.menu)
			}
			answer = next
		}
	}
	return answer, why, nil
}

// inTheWay tells whether a person has to give the attribute another value first.
func (u usedAnswer) inTheWay() bool {
	return u.shown == goneNumber || u.shown == goneName || u.shown == goneNo
}

// text is what the documentation of the attribute says.
func (u usedAnswer) text() string {
	const first = "write another value and apply that before you remove the item, also before a `terraform destroy` of both."
	switch u.shown {
	case goneNumber:
		return fmt.Sprintf("RouterOS removes an item of `%s` that is in use here, and this then names nothing: %s", u.menu, first)
	case goneName:
		return fmt.Sprintf("RouterOS removes an item of `%s` that is in use here, and its name stays: %s", u.menu, first)
	case goneNo:
		return fmt.Sprintf("RouterOS refuses to remove an item of `%s` that is in use here: %s", u.menu, first)
	case goneItem:
		return fmt.Sprintf("When the item of `%s` that this names is removed, RouterOS removes this one, too.", u.menu)
	case readAbsent, "":
		return fmt.Sprintf("When the item of `%s` that this names is removed, RouterOS leaves no value here.", u.menu)
	}
	return fmt.Sprintf("When the item of `%s` that this names is removed, RouterOS writes `%s` here.", u.menu, u.shown)
}

// example is that of the own part, with a comment on the resource where one of its
// attributes refers to another resource which cannot go first.
func (g *generated) example() string {
	file, diags := hclsyntax.ParseConfig([]byte(g.own.Example), "example", hcl.InitialPos)
	if diags.HasErrors() {
		return g.own.Example // exampleLabel says so
	}
	out := g.own.Example
	for _, b := range slices.Backward(file.Body.(*hclsyntax.Body).Blocks) {
		if b.Type != "resource" || len(b.Labels) != 2 || b.Labels[0] != g.own.Resource {
			continue
		}
		var names []string
		for _, name := range slices.Sorted(maps.Keys(g.used)) {
			if a := b.Body.Attributes[name]; a != nil && g.used[name].inTheWay() && len(a.Expr.Variables()) > 0 {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			at := b.DefRange().Start.Byte
			out = out[:at] + fmt.Sprintf("# Before you remove what %s refers to, write another value here and apply that.\n", strings.Join(names, " or ")) + out[at:]
		}
	}
	return out
}

// addReads puts what the probe read of each value into the results of the list probe, for
// the check of the resources that are there. A secret says nothing: the probe wrote no
// value of a person.
func addReads(lists map[string]probeDump, dumps map[string]syntaxDump, dir string) error {
	reads, err := loadReadDumps(filepath.Join(dir, "reads"))
	if err != nil {
		return err
	}
	samples, err := loadSamples(filepath.Join(dir, "samples.txt"))
	if err != nil {
		return err
	}
	for v, answers := range reads {
		if lists[v].Args == nil {
			lists[v] = probeDump{Args: map[string]argBehavior{}, Menus: lists[v].Menus}
		}
		for key, a := range answers {
			menu, arg, _ := strings.Cut(key, " ")
			syntax, ok := dumps[v].get(menu, arg)
			if !ok {
				continue
			}
			line, _ := samplesFor(samples, menu, arg)
			b, ok := lists[v].Args[key]
			if !ok {
				b = argBehavior{Obs: obsUnknown, Why: "not written"}
			}
			for _, written := range slices.Sorted(maps.Keys(a.shown)) {
				if meant(arg, syntax, line.values, written) {
					b.After = append(b.After, wroteRead{written, a.shown[written]})
				}
			}
			lists[v].Args[key] = b
		}
	}
	return nil
}
