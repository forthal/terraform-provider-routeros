package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// ownCareful is an attribute where a value can cut the connection of the probe
// and the tests, or restart the router. Neither writes any other value there.
type ownCareful struct {
	Only     []string `yaml:"only"`     // the values that are safe
	Disabled []string `yaml:"disabled"` // those that are, too, while the item is disabled
	Why      string   `yaml:"why"`
}

func (c ownCareful) check() error {
	if len(c.Only) == 0 || strings.TrimSpace(c.Why) == "" {
		return errors.New("it takes only (the values that are safe) and why")
	}
	return nil
}

// allows tells whether a value may be written to an item, on or off.
func (c ownCareful) allows(v string, disabled bool) bool {
	same := func(w string) bool { return yesNo(w) == yesNo(v) }
	return slices.ContainsFunc(c.Only, same) || disabled && slices.ContainsFunc(c.Disabled, same)
}

// carefulRouter refuses what an own part calls careful, and the risky fields
// (risky.go), with a guardRefusal. Everything that the probe writes goes through
// here, wherever the value is from: the syntax, samples.txt, a setup, or what puts a
// field back. Only an unset (the default) and the value of the router before the
// probe always pass, and an item that another one needs may name others of the same
// setup (ofSetup): the own part of its menu does not know what the probe calls them.
type carefulRouter struct {
	probeRouter
	careful map[string]map[string]ownCareful // by menu and attribute
	// switched are the menus whose items can be disabled: enabledMenus says where the
	// probe may do without.
	switched map[string]bool
	found    map[string]string // the first value read, by menu, id and argument
	made     map[string]string // the names of the items of a setup, by menu and id
}

func (c *carefulRouter) run(ctx context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	i := strings.LastIndex(sentence[0], "/")
	path, cmd := sentence[0][:i], sentence[0][i+1:]
	rules := c.careful[path]
	guarded := len(rules) > 0 || c.switched[path]
	switch cmd {
	case "add", "set", "unset":
		if !guarded {
			break
		}
		if err := c.refuse(ctx, path, cmd, sentence[1:], rules); err != nil {
			return nil, nil, err
		}
	}
	rows, done, err := c.probeRouter.run(ctx, sentence...)
	if err != nil {
		return rows, done, err
	}
	switch {
	case cmd == "print" && guarded:
		c.remember(path, rows)
	case cmd == "add" && ctx.Value(ofSetup{}) != nil && done["ret"] != "":
		if c.made == nil {
			c.made = map[string]string{}
		}
		c.made[path+" "+done["ret"]] = wordOf(sentence, "name")
	case cmd == "remove":
		delete(c.made, path+" "+wordOf(sentence, ".id"))
	}
	return rows, done, nil
}

// wordOf is the value of an argument in a sentence.
func wordOf(sentence []string, arg string) string {
	for _, w := range sentence[1:] {
		if v, ok := strings.CutPrefix(w, "="+arg+"="); ok {
			return v
		}
	}
	return ""
}

// ownName is how the setups call their items. No router has such a name of its own, so
// an item of another menu that happens to be called the same is not meant by it.
var ownName = regexp.MustCompile(`^(t012|lifecycle)-`)

// namesMade tells whether a value names items of the setup, and nothing else.
func (c *carefulRouter) namesMade(v string) bool {
	made := slices.Collect(maps.Values(c.made))
	return !slices.ContainsFunc(strings.Split(v, ","), func(name string) bool {
		return !ownName.MatchString(name) || !slices.Contains(made, name)
	})
}

// guardRefusal is the error of a command that the probe did not send. RouterOS has not
// seen it, so it says nothing about what RouterOS takes: whatever would follow from the
// answer is unknown, with this as the reason.
type guardRefusal struct{ path, arg, value, why string }

func (e *guardRefusal) Error() string {
	return fmt.Sprintf("the probe does not write %s %s=%s: %s", e.path, e.arg, e.value, e.why)
}

// ofGuard tells whether an error is one.
func ofGuard(err error) bool {
	var refusal *guardRefusal
	return errors.As(err, &refusal)
}

// routerSays tells whether RouterOS refused a command with a message like this.
func routerSays(re *regexp.Regexp, err error) bool {
	return err != nil && !ofGuard(err) && re.MatchString(err.Error())
}

// ofSetup marks the context of an item that another one needs, which a person has
// written: it can be enabled.
type ofSetup struct{}

func withSetup(ctx context.Context) context.Context { return context.WithValue(ctx, ofSetup{}, true) }

func (c *carefulRouter) remember(path string, rows []map[string]string) {
	if c.found == nil {
		c.found = map[string]string{}
	}
	for _, row := range rows {
		for arg, v := range row {
			key := path + " " + row[".id"] + " " + arg
			if _, ok := c.found[key]; !ok {
				c.found[key] = v
			}
		}
	}
}

func (c *carefulRouter) refuse(ctx context.Context, path, cmd string, words []string, rules map[string]ownCareful) error {
	refusedFor := func(arg, v, why string) error {
		return &guardRefusal{path, arg, v, why}
	}
	refused := func(arg, v string) error { return refusedFor(arg, v, rules[snake(arg)].Why) }
	args := map[string]string{} // what the command writes
	unset := map[string]bool{}
	id := ""
	for _, w := range words {
		k, v, _ := strings.Cut(strings.TrimPrefix(w, "="), "=")
		switch {
		case !strings.HasPrefix(w, "="):
		case k == ".id" || k == "numbers":
			id = v
		case cmd == "unset" && k == "value-name":
			unset[v] = true
		case strings.HasPrefix(k, "!"):
			unset[k[1:]] = true
		default:
			args[k] = v
		}
	}
	item := map[string]string{} // as it is now
	if id != "" {
		rows, _, err := c.probeRouter.run(ctx, path+"/print", "?.id="+id)
		if err != nil {
			return err
		}
		if len(rows) == 1 {
			item = rows[0]
			c.remember(path, rows)
		}
	}
	state := func(m map[string]string) string { return yesNo(m["disabled"]) }
	disabled := state(item) == "yes"
	if _, ok := args["disabled"]; ok {
		disabled = state(args) == "yes"
	} else if unset["disabled"] {
		disabled = false
	}
	enables := !disabled && (cmd == "add" || state(item) == "yes")
	if rule, ok := rules["disabled"]; ok && enables && !rule.allows("no", false) {
		return refused("disabled", "no")
	}
	if c.switched[path] && enables && enabledMenus[path] == "" && ctx.Value(ofSetup{}) == nil && yesNo(c.found[path+" "+id+" disabled"]) != "no" {
		return refusedFor("disabled", "no", "enabled, it can cut the connection (enabledMenus in risky.go)")
	}
	if c.switched[path] && !disabled {
		// What the item will have. One that was on before the probe may have it back.
		wasOn := cmd != "add" && yesNo(c.found[path+" "+id+" disabled"]) != "yes"
		has := maps.Clone(args)
		if enables {
			for arg, v := range item {
				if _, ok := args[arg]; !ok && !unset[arg] {
					has[arg] = v
				}
			}
		}
		for _, arg := range slices.Sorted(maps.Keys(has)) {
			before, known := c.found[path+" "+id+" "+arg]
			hadIt := wasOn && known && before == has[arg]
			if takesEveryInterface(arg, has[arg]) && !hadIt {
				return refusedFor(arg, has[arg], whyNotEvery)
			}
		}
	}
	for _, arg := range slices.Sorted(maps.Keys(args)) {
		rule, ok := rules[snake(arg)]
		if before, known := c.found[path+" "+id+" "+arg]; !ok || known && cmd != "add" && args[arg] == before {
			continue
		}
		ofOwn := cmd == "add" && ctx.Value(ofSetup{}) != nil && c.namesMade(args[arg])
		if !ofOwn && !rule.allows(args[arg], disabled) {
			return refused(arg, args[arg])
		}
	}
	// An item that goes on keeps what it was given while it was off.
	if !disabled && state(item) == "yes" {
		for _, arg := range slices.Sorted(maps.Keys(item)) {
			if _, ok := args[arg]; ok || unset[arg] || arg == "disabled" {
				continue
			}
			if rule, ok := rules[snake(arg)]; ok && rule.allows(item[arg], true) && !rule.allows(item[arg], false) {
				return refused(arg, item[arg])
			}
		}
	}
	return nil
}

// checkCareful refuses a name that no release has: a typo would let the probe
// write anything.
func checkCareful(careful map[string]map[string]ownCareful, dumps map[string]syntaxDump) error {
	var errs []error
	for _, path := range slices.Sorted(maps.Keys(careful)) {
		for _, name := range slices.Sorted(maps.Keys(careful[path])) {
			known := false
			for _, dump := range dumps {
				known = known || slices.ContainsFunc(dump.args(path), func(arg string) bool { return snake(arg) == name })
			}
			if !known {
				errs = append(errs, fmt.Errorf("careful: %s has no argument for %s", path, name))
			}
			if err := careful[path][name].check(); err != nil {
				errs = append(errs, fmt.Errorf("careful: %s %s: %w", path, name, err))
			}
		}
	}
	return errors.Join(errs...)
}

// newCarefulRouter is a router that refuses what is not safe in the menus of a dump:
// what the own parts call careful, the risky fields, and an item that is enabled.
func newCarefulRouter(r probeRouter, own map[string]map[string]ownCareful, dump syntaxDump) (*carefulRouter, error) {
	var menus []string
	for key := range dump {
		path, _, _ := strings.Cut(key, " ")
		menus = append(menus, path)
	}
	careful, err := allCareful(own, menus)
	return &carefulRouter{probeRouter: r, careful: careful, switched: switchedMenus(dump)}, err
}

// switchedMenus are the menus of a dump whose items can be disabled.
func switchedMenus(dump syntaxDump) map[string]bool {
	out := map[string]bool{}
	for key := range dump {
		if path, arg, _ := strings.Cut(key, " "); arg == "disabled" {
			out[path] = true
		}
	}
	return out
}
