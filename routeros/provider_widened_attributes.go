package routeros

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// Attributes that were a number or a bool in a release, and are text now
// because RouterOS takes more: a word (unlimited), a range, a time. Terraform
// turns the number or the bool of a configuration into text, so it keeps
// working, and a state upgrader (upgradeNumbersToStrings, upgradeBoolsToStrings)
// does the same to the state. Left out, a setting keeps the value it has on the
// router (ADR-0003, decision 8).

// upgradeBoolsToStrings is upgradeNumbersToStrings for attributes that were
// bools (PropBoolOrWordRw). RouterOS takes yes and no for them, but not true and
// false: the provider sends yes and no, and has true and false in the state, so
// that an expression that uses the attribute as a condition keeps working.
func upgradeBoolsToStrings(r *schema.Resource, keys ...string) *schema.Resource {
	replace := func(d *schema.ResourceData, keys []string, words map[string]string) diag.Diagnostics {
		for _, k := range keys {
			if w, ok := words[d.Get(k).(string)]; ok {
				if err := d.Set(k, w); err != nil {
					return diag.FromErr(err)
				}
			}
		}
		return nil
	}
	aroundCalls(r,
		func(d *schema.ResourceData) diag.Diagnostics {
			sent := slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return staysLeftOut(d, k) })
			return replace(d, sent, map[string]string{"true": "yes", "false": "no"})
		},
		func(d *schema.ResourceData) diag.Diagnostics {
			return replace(d, keys, map[string]string{"yes": "true", "no": "false"})
		})
	return upgradeToStrings(r, schema.TypeBool, keys...)
}

// readHiddenAs is for attributes whose value RouterOS does not show when it is
// the one words gives (the address 0.0.0.0 of a hotspot user): the state has
// that value then. Without it a configuration that sets it would show a change
// in every plan. A value changed to the hidden one outside Terraform is no
// longer in the state either: otherwise the state would keep it, and no plan
// would show that the router lacks the value of the configuration.
func readHiddenAs(r *schema.Resource, words map[string]string) *schema.Resource {
	read := r.ReadContext
	r.ReadContext = func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
		old := make(map[string]string, len(words))
		for k := range words {
			old[k] = d.Get(k).(string)
			if err := d.Set(k, ""); err != nil {
				return diag.FromErr(err)
			}
		}
		diags := read(ctx, d, m)
		if diags.HasError() {
			for k, v := range old {
				if err := d.Set(k, v); err != nil {
					diags = append(diags, diag.FromErr(err)...)
				}
			}
		}
		return diags
	}
	aroundCalls(r, nil, func(d *schema.ResourceData) diag.Diagnostics {
		for k, w := range words {
			if d.Get(k).(string) == "" {
				if err := d.Set(k, w); err != nil {
					return diag.FromErr(err)
				}
			}
		}
		return nil
	})
	return r
}

// aroundCalls runs before in front of a create and an update of r, and after
// behind each call that reads the item, if it is there.
func aroundCalls(r *schema.Resource, before, after func(*schema.ResourceData) diag.Diagnostics) {
	wrap := func(call func(context.Context, *schema.ResourceData, any) diag.Diagnostics, writes bool,
	) func(context.Context, *schema.ResourceData, any) diag.Diagnostics {
		return func(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
			var diags diag.Diagnostics
			if writes && before != nil {
				diags = before(d)
			}
			if !diags.HasError() {
				diags = append(diags, call(ctx, d, m)...)
			}
			// After an error too: the state must not have the form that is sent.
			if d.Id() != "" {
				diags = append(diags, after(d)...)
			}
			return diags
		}
	}
	r.CreateContext = wrap(r.CreateContext, true)
	r.UpdateContext = wrap(r.UpdateContext, true)
	r.ReadContext = wrap(r.ReadContext, false)
}

// PropBoolOrWordRw is an optional attribute that takes yes, no or one of words.
// Its resource goes through upgradeBoolsToStrings.
func PropBoolOrWordRw(description string, words ...string) *schema.Schema {
	return &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      fmt.Sprintf("%s `true`, `false` or `%s`.", description, strings.Join(words, "`, `")),
		ValidateFunc:     validation.StringInSlice(append([]string{"true", "false", "yes", "no"}, words...), false),
		DiffSuppressFunc: NotUserProvidedOr(boolWordEqual),
	}
}

// boolWordEqual takes yes for true and no for false.
func boolWordEqual(_, old, new string, _ *schema.ResourceData) bool {
	return old != "" && boolWord(old) == boolWord(new)
}

func boolWord(s string) string {
	switch s {
	case "yes":
		return "true"
	case "no":
		return "false"
	}
	return s
}

// PropNumberNameRw is an optional setting that takes a number or a word.
func PropNumberNameRw(n numberNames, description string) *schema.Schema {
	return &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      description,
		ValidateFunc:     n.Validate,
		DiffSuppressFunc: NotUserProvidedOr(n.Equal),
	}
}

// Numbers and words of single attributes, all of them numbers in a release. A name with the number 0 is what
// RouterOS writes for 0. RouterOS stores 2147483647 for a larger number where
// that is the largest one, and reads -1 as unlimited (7.25.3).
var (
	keepaliveTimeouts = numberNames{setting: true, max: math.MaxInt32, names: map[string]uint64{"disabled": 0}}
	hopLimits         = numberNames{setting: true, max: math.MaxUint8, names: map[string]uint64{"unspecified": 0}}
	advertisedMtus    = numberNames{setting: true, max: maxUint32, names: map[string]uint64{"unspecified": 0}}
	macLimits         = numberNames{setting: true, max: math.MaxInt32, others: []string{"unlimited"}, short: map[string]string{"-1": "unlimited"}}
	bridgeHorizons    = numberNames{setting: true, max: maxUint32, anyNumber: true, others: []string{"none"}}
	baudRates         = numberNames{setting: true, max: math.MaxInt64, others: []string{"off"}}
	tdmaPeriods       = numberNames{setting: true, min: 1, max: 10, others: []string{"auto"}}
	newPriorities     = numberNames{setting: true, max: math.MaxUint16, others: []string{"from-ingress"}}
	newDscps          = numberNames{setting: true, max: 63, others: []string{"from-priority", "from-priority-to-high-3-bits"}}
	dhcpOptionCodes   = numberNames{setting: true, min: 1, max: 254, names: map[string]uint64{"vendor-specific": 43}}
	// The client takes more names than the server.
	dhcpClientOptionCodes = numberNames{setting: true, min: 1, max: 254, names: map[string]uint64{
		"hostname": 12, "vendor-specific": 43, "vendor-class-id": 60, "client-id": 61,
	}}
)

// numberRange is a number up to 65535 or a range of them (80-90), if negated
// also with a "!" in front.
type numberRange struct{ negated bool }

// value is v in one form for each way to write it: 80-80 is 80.
func (n numberRange) value(v string) (string, bool) {
	not := ""
	if s, found := strings.CutPrefix(v, "!"); found && n.negated {
		not, v = "!", s
	}
	first, last, isRange := strings.Cut(v, "-")
	from, ok := parseWholeNumber(first)
	if !ok || from > math.MaxUint16 {
		return "", false
	}
	out := not + strconv.FormatUint(from, 10)
	if !isRange {
		return out, true
	}
	to, ok := parseWholeNumber(last)
	if !ok || to > math.MaxUint16 {
		return "", false
	}
	if to != from {
		out += "-" + strconv.FormatUint(to, 10)
	}
	return out, true
}

func (n numberRange) Validate(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	if _, ok := n.value(v); ok {
		return nil, nil
	}
	expected := "a number from 0 to 65535 or a range (80-90)"
	if n.negated {
		expected += ", with a ! in front to match everything else"
	}
	return nil, []error{fmt.Errorf("expected %s to be %s, got %q", k, expected, v)}
}

func (n numberRange) Equal(_, old, new string, _ *schema.ResourceData) bool {
	o, ok1 := n.value(old)
	w, ok2 := n.value(new)
	return ok1 && ok2 && o == w
}

// netmaskLength is the prefix length of a netmask: 24 for 24 and for
// 255.255.255.0, which RouterOS reads back as 24.
func netmaskLength(v string) (int, bool) {
	if n, ok := parseWholeNumber(v); ok {
		return int(min(n, 33)), n <= 32
	}
	a, err := netip.ParseAddr(v)
	if err != nil || !a.Is4() {
		return 0, false
	}
	ones, bits := net.IPMask(a.AsSlice()).Size()
	return ones, bits != 0
}

func validateNetmask(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	if _, ok := netmaskLength(v); ok {
		return nil, nil
	}
	return nil, []error{fmt.Errorf("expected %s to be a number from 0 to 32 or a netmask (255.255.255.0), got %q", k, v)}
}

func netmaskEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, ok1 := netmaskLength(old)
	n, ok2 := netmaskLength(new)
	return ok1 && ok2 && o == n
}

// validateTimeSet is for a time that was a number in a release, which took no
// empty text. RouterOS refuses that, too.
var validateTimeSet = validation.All(validation.StringIsNotEmpty, ValidationTimeOr())

func sameValue(_, old, new string, _ *schema.ResourceData) bool { return old == new }

// macEqual compares MAC addresses: 02-00-00-00-01-0a is 02:00:00:00:01:0A.
func macEqual(_, old, new string, _ *schema.ResourceData) bool {
	return old != "" && normalizeMac(old) == normalizeMac(new)
}

// upgradeToStrings adds a schema version to the resource r in which the
// attributes keys, of the type old until then, are strings. The upgraders r
// already has stay in front of it.
func upgradeToStrings(r *schema.Resource, old schema.ValueType, keys ...string) *schema.Resource {
	types := make(map[string]schema.ValueType, len(keys))
	for _, k := range keys {
		types[k] = old
	}
	// The older upgraders took the type of these attributes from the schema of
	// today; they had the old one in every earlier version.
	for i := range r.StateUpgraders {
		r.StateUpgraders[i].Type = stateTypeStringsTo(old, r.StateUpgraders[i].Type, keys)
	}
	r.StateUpgraders = append(r.StateUpgraders, schema.StateUpgrader{
		Version: r.SchemaVersion,
		Type:    stateTypeWithOldTypes(r.Schema, types),
		Upgrade: stateMigrationNumberToString(keys...),
	})
	r.SchemaVersion++
	return r
}
