package routeros

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// Validation of attributes against what RouterOS takes. The ranges and the
// keywords are those of the syntax dumps of all supported releases
// (tools/schema_changes/syntax): a value one of them takes passes, so a keyword
// of the newest release passes on an older one too, and the router refuses it.

const maxUint32 = math.MaxUint32

// ValidationTlsVersion is for the tls_version of every server and client.
var ValidationTlsVersion = validation.StringInSlice([]string{"any", "only-1.2", "min-1.2", "min-1.3", "only-1.3"}, false)

// wifiBands are the bands of the wifi drivers.
var wifiBands = []string{"2ghz-ax", "2ghz-be", "2ghz-g", "2ghz-n", "5ghz-a", "5ghz-ac", "5ghz-ax", "5ghz-be",
	"5ghz-n", "6ghz-ax", "6ghz-be", "60ghz-ad", "s1ghz-ah"}

// ValidationSecretLen is validation.StringLenBetween for a secret, or a text
// that can come from a sensitive variable: the message does not show the value,
// as Terraform would print it.
func ValidationSecretLen(min, max int) schema.SchemaValidateFunc {
	return func(i interface{}, k string) ([]string, []error) {
		v, ok := i.(string)
		if !ok {
			return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
		}
		if len(v) < min || len(v) > max {
			return nil, []error{fmt.Errorf("expected length of %s to be in the range (%d - %d), got %d", k, min, max, len(v))}
		}
		return nil, nil
	}
}

// ValidationHttpUrl takes a URL with http://, not https://. Its message does not
// show the value, which can come from a sensitive variable; the one of
// validation.IsURLWithScheme does.
func ValidationHttpUrl(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	// The error of url.Parse has the value, too.
	if u, err := url.Parse(v); err != nil || u.Scheme != "http" || u.Host == "" {
		return nil, []error{fmt.Errorf("expected %s to be a valid URL with a host that starts with http://", k)}
	}
	return nil, nil
}

// ValidationInt is validation.IntBetween with a largest value that may not fit
// into an int: the provider is built for 32-bit systems too.
func ValidationInt(min, max int64) schema.SchemaValidateFunc {
	return func(i interface{}, k string) ([]string, []error) {
		v, ok := i.(int)
		if !ok {
			return nil, []error{fmt.Errorf("expected type of %s to be integer", k)}
		}
		if n := int64(v); n < min || n > max {
			return nil, []error{fmt.Errorf("expected %s to be in the range (%d - %d), got %d", k, min, max, v)}
		}
		return nil, nil
	}
}

// ValidationTimeBetween is ValidationDurationBetween for limits that are no whole seconds, or that
// do not fit into an int of a 32-bit system. The limits are as RouterOS writes them.
func ValidationTimeBetween(shortest, longest string) func(any, string) ([]string, []error) {
	return func(i any, k string) ([]string, []error) {
		v, ok := i.(string)
		if !ok {
			return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
		}
		lo, errLo := ParseDuration(shortest, time.Second)
		hi, errHi := ParseDuration(longest, time.Second)
		if d, err := ParseDuration(v, time.Second); errors.Join(errLo, errHi, err) != nil || d < lo || d > hi {
			return nil, []error{fmt.Errorf("expected %s to be a time from %s to %s, got %q", k, shortest, longest, v)}
		}
		return nil, nil
	}
}

// asForm is the number of an autonomous system: 65000, 0x10, 1.10 or .10, and -0,
// which RouterOS takes for 0.
const asForm = `[ +]*((0[xX][0-9a-fA-F]+|\d+)(\.(0[xX][0-9a-fA-F]+|\d+))?|\.\d+|-0)`

var (
	reWholeNumber = regexp.MustCompile(`^(0[xX][0-9a-fA-F]+|\d+)$`)
	// 10M, 1.5k and 1.5 (which RouterOS cuts down to 1).
	reNumberWithUnit  = regexp.MustCompile(`^(\d+(\.\d+)?|\.\d+)[kKMGTP]?$`)
	reSignedNumber    = regexp.MustCompile(`^-(0[xX][0-9a-fA-F]*|\d+)$`)
	reZero            = regexp.MustCompile(`^(-?0[xX]?|-0[xX]?0+)$`)
	reAsNumber        = regexp.MustCompile(`^` + asForm + `$`)
	reAsConfederation = regexp.MustCompile(`^` + asForm + `(/` + asForm + `)?$`)
)

// parseWholeNumber reads a decimal or a hexadecimal (0x10) number as RouterOS
// does: 010 is ten.
func parseWholeNumber(s string) (uint64, bool) {
	if !reWholeNumber.MatchString(s) {
		return 0, false
	}
	base := 10
	if len(s) > 2 && (s[1] == 'x' || s[1] == 'X') {
		s, base = s[2:], 16
	}
	n, err := strconv.ParseUint(s, base, 64)
	return n, err == nil
}

// cleanNumber is the number v without what RouterOS skips in front of one: a
// space and a plus. It reads -0 and 0x as 0.
func cleanNumber(v string) string {
	s := strings.TrimPrefix(strings.TrimLeft(v, " "), "+")
	if reZero.MatchString(s) {
		return "0"
	}
	return s
}

// isAnyNumber is true for a number of any size, also a negative one.
func isAnyNumber(v string) bool {
	s := cleanNumber(v)
	return reWholeNumber.MatchString(s) || reNumberWithUnit.MatchString(s) || reSignedNumber.MatchString(s)
}

// ValidationNumber is for a text attribute that takes only a whole number from
// min to max: decimal, hexadecimal (0x10) or with a unit (10M), as RouterOS
// reads numbers. A number with a unit is not compared with the range. Words are
// other values the argument takes next to numbers. The empty string passes: a
// module may give it for "not set".
func ValidationNumber(min, max uint64, words ...string) schema.SchemaValidateFunc {
	return validateNumber(true, min, max, words)
}

// ValidationWholeNumber is ValidationNumber without units and fractions, for an
// attribute that was a number in a release: 1k never worked there, and HexEqual
// does not know that RouterOS reads it back as 1000.
func ValidationWholeNumber(min, max uint64, words ...string) schema.SchemaValidateFunc {
	return validateNumber(false, min, max, words)
}

func validateNumber(units bool, min, max uint64, words []string) schema.SchemaValidateFunc {
	return func(i interface{}, k string) ([]string, []error) {
		v, ok := i.(string)
		if !ok {
			return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
		}
		if v == "" {
			return nil, nil
		}
		for _, w := range words {
			if v == w {
				return nil, nil
			}
		}
		s := cleanNumber(v)
		if n, ok := parseWholeNumber(s); ok {
			if n >= min && n <= max {
				return nil, nil
			}
		} else if units && !reWholeNumber.MatchString(s) && reNumberWithUnit.MatchString(s) {
			return nil, nil
		}
		expected := fmt.Sprintf("a number from %d to %d", min, max)
		if len(words) > 0 {
			expected += " or " + strings.Join(words, ", ")
		}
		return nil, []error{fmt.Errorf("expected %s to be %s, got %q", k, expected, v)}
	}
}

// ValidationNameOrNumber is for the name of an item in an argument where RouterOS
// also takes the internal number of the item. It reads a whole number as that
// number, never as a name, and stores one that is negative or above 2147483647 as
// another number: only those are refused. The router knows the names.
func ValidationNameOrNumber(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	s := cleanNumber(v)
	if !reWholeNumber.MatchString(s) && !reSignedNumber.MatchString(s) {
		return nil, nil
	}
	if n, ok := parseWholeNumber(s); ok && n <= math.MaxInt32 {
		return nil, nil
	}
	return nil, []error{fmt.Errorf("expected %s to be a name or a number from 0 to %d, got %q", k, math.MaxInt32, v)}
}

// ValidationAsNumber is for the number of an autonomous system: a whole number
// or the asdot notation (1.10 for 65546).
func ValidationAsNumber(i interface{}, k string) ([]string, []error) {
	return validateAs(i, k, reAsNumber, "65000 or 1.10")
}

// ValidationAsConfederation takes a confederation and the number in it (43/34)
// too, which RouterOS takes for a BGP instance and the remote side of a
// connection only.
func ValidationAsConfederation(i interface{}, k string) ([]string, []error) {
	return validateAs(i, k, reAsConfederation, "65000, 1.10 or, in a confederation, 43/34")
}

func validateAs(i interface{}, k string, re *regexp.Regexp, forms string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	if v == "" {
		return nil, nil
	}
	valid := re.MatchString(v)
	for _, part := range strings.Split(v, "/") {
		_, ok := asNumber(part) // not too large either: RouterOS stores 4294967296 as 0
		valid = valid && ok
	}
	if valid {
		return nil, nil
	}
	return nil, []error{fmt.Errorf("expected %s to be the number of an autonomous system (%s), got %q", k, forms, v)}
}

// asNumber is the number of an autonomous system as RouterOS reads it back:
// 65546 for 1.10, and 8 for 010, as only here a leading zero is octal (08 is 8).
func asNumber(s string) (uint64, bool) {
	s = strings.TrimLeft(s, " +")
	if !reAsNumber.MatchString(s) {
		return 0, false
	}
	high, low, dotted := strings.Cut(s, ".")
	if !dotted {
		s = strings.TrimPrefix(s, "-") // -0
		n, err := strconv.ParseUint(s, 0, 32)
		if errors.Is(err, strconv.ErrSyntax) {
			n, err = strconv.ParseUint(s, 10, 32)
		}
		return n, err == nil
	}
	if high == "" {
		high = "0"
	}
	h, err1 := strconv.ParseUint(high, 0, 16)
	l, err2 := strconv.ParseUint(low, 0, 16)
	return h<<16 | l, err1 == nil && err2 == nil
}

// AsEqual is a DiffSuppressFunc for the number of an autonomous system, also
// one in a confederation.
func AsEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, w := strings.Split(old, "/"), strings.Split(new, "/")
	return slices.EqualFunc(o, w, func(a, b string) bool {
		x, ok1 := asNumber(a)
		y, ok2 := asNumber(b)
		return ok1 && ok2 && x == y
	})
}

// maskedNumberEqual is a DiffSuppressFunc for a number with or without a mask, also
// with a "!" in front: RouterOS reads 16/240 back as 0x10/0xf0.
func maskedNumberEqual(_, old, new string, _ *schema.ResourceData) bool {
	o, negatedOld := strings.CutPrefix(old, "!")
	n, negatedNew := strings.CutPrefix(new, "!")
	return negatedOld == negatedNew && slices.EqualFunc(strings.Split(o, "/"), strings.Split(n, "/"), func(a, b string) bool {
		x, ok1 := parseWholeNumber(a)
		y, ok2 := parseWholeNumber(b)
		return ok1 && ok2 && x == y
	})
}

// A time as RouterOS reads one: 90, 1.5h, 1d2h, 01:30:00, 1:30 (hours and
// minutes), 1d 02:00:00.
var reTime = regexp.MustCompile(`^(-0| *[0-9.][0-9.:smhdwu ]*)$`)

// ValidationTimeOr is for a time interval, or one of the words the argument
// takes next to it. It refuses text that cannot be a time, not every wrong one.
func ValidationTimeOr(words ...string) schema.SchemaValidateFunc {
	return func(i interface{}, k string) ([]string, []error) {
		v, ok := i.(string)
		if !ok {
			return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
		}
		if v == "" || slices.Contains(words, v) || reTime.MatchString(v) {
			return nil, nil
		}
		expected := "a time (90, 5m, 1d2h)"
		if len(words) > 0 {
			expected += " or one of " + strings.Join(words, ", ")
		}
		return nil, []error{fmt.Errorf("expected %s to be %s, got %q", k, expected, v)}
	}
}

// ValidationTimeFrom is ValidationTimeOr for an argument that refuses a shorter time: interim-update takes disabled, and
// not 0. Text that ValidationTimeOr takes and that cannot be compared passes.
func ValidationTimeFrom(shortest string, words ...string) func(any, string) ([]string, []error) {
	return func(i interface{}, k string) ([]string, []error) {
		if warnings, errs := ValidationTimeOr(words...)(i, k); len(errs) > 0 || i == "" || slices.Contains(words, i.(string)) {
			return warnings, errs
		}
		least, errLeast := ParseDuration(shortest, time.Second)
		if d, err := ParseDuration(i.(string), time.Second); errLeast != nil || err == nil && d < least {
			return nil, []error{fmt.Errorf("expected %s to be a time of at least %s or one of %s, got %q",
				k, shortest, strings.Join(words, ", "), i)}
		}
		return nil, nil
	}
}

// numberNames is an argument that takes a number or one of the names RouterOS
// has for some of them, and reads a number back as its name, or in hexadecimal
// (2048 as ip, 5 as 0x5). A matcher takes a "!" in front.
type numberNames struct {
	// setting is for a value to set that was a number in a release: it takes no
	// "!", which is for matchers, and no empty text.
	setting bool
	// notEmpty is for a matcher that was a number in a release: no empty text.
	notEmpty bool
	min      uint64 // for Validate only
	max      uint64
	names    map[string]uint64
	others   []string // names that stand for no number
	// short has text that looks like a number and that RouterOS completes to a name.
	short map[string]string
	// units lets Validate pass a number with a unit or a fraction, for an
	// attribute that took any text in a release.
	units bool
	// anyNumber lets Validate pass a negative or too large number, for an
	// attribute that was a number in a release and that no router was at hand
	// for, to show that RouterOS refuses it or stores another one.
	anyNumber bool
}

// value is v in one form for each way to write it: the name for a number that
// has one, else the number.
func (n numberNames) value(v string) (string, bool) {
	not := ""
	if s, found := strings.CutPrefix(v, "!"); found && !n.setting {
		not, v = "!", s
	}
	if name, ok := n.short[v]; ok {
		return not + name, true
	}
	for _, name := range n.others {
		if strings.EqualFold(v, name) {
			return not + name, true
		}
	}
	number, ok := parseWholeNumber(v)
	for name, num := range n.names {
		if strings.EqualFold(v, name) || ok && number == num {
			return not + name, true
		}
	}
	if !ok || number > n.max {
		return "", false
	}
	return not + strconv.FormatUint(number, 10), true
}

// Validate refuses a value that is no name and no number of the range.
func (n numberNames) Validate(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	if number, isNumber := parseWholeNumber(v); !isNumber || number >= n.min {
		if _, ok := n.value(v); ok || v == "" && !n.setting && !n.notEmpty || n.anyNumber && isAnyNumber(v) {
			return nil, nil
		}
		if _, errs := ValidationNumber(n.min, n.max)(v, k); n.units && len(errs) == 0 {
			return nil, nil
		}
	}
	names := append([]string{}, n.others...)
	for name := range n.names {
		names = append(names, name)
	}
	slices.Sort(names)
	expected := fmt.Sprintf("a number from %d to %d", n.min, n.max)
	if len(names) > 0 {
		expected += " or one of " + strings.Join(names, ", ")
	}
	return nil, []error{fmt.Errorf("expected %s to be %s, got %q", k, expected, v)}
}

// Equal is a DiffSuppressFunc: a number is no change of the same number
// written in another way or of its name.
func (n numberNames) Equal(_, old, new string, _ *schema.ResourceData) bool {
	o, ok1 := n.value(old)
	w, ok2 := n.value(new)
	return ok1 && ok2 && o == w
}

// normalize is the form in which ListEqual compares the values of a list.
func (n numberNames) normalize(v string) string {
	if s, ok := n.value(v); ok {
		return s
	}
	return v
}

// The names of the numbers, as RouterOS 7.25.3 reads each number back.
var (
	arpOpcodes = numberNames{max: math.MaxUint16, units: true, names: map[string]uint64{
		"request": 1, "reply": 2, "request-reverse": 3, "reply-reverse": 4, "drarp-request": 5, "drarp-reply": 6,
		"drarp-error": 7, "inarp-request": 8, "inarp-reply": 9, "arp-nak": 10,
	}}
	arpPacketTypes = numberNames{max: math.MaxUint16}
	macProtocols   = numberNames{max: math.MaxUint16, short: map[string]string{
		"8": "802.2", "80": "802.2", "802": "802.2",
	}, names: map[string]uint64{
		"length": 1, "802.2": 0x0004, "ip": 0x0800, "arp": 0x0806, "rarp": 0x8035, "vlan": 0x8100, "ipx": 0x8137, "ipv6": 0x86dd,
		"lacp": 0x8809, "mpls-unicast": 0x8847, "mpls-multicast": 0x8848, "pppoe-discovery": 0x8863, "pppoe": 0x8864,
		"dot1x": 0x888e, "service-vlan": 0x88a8, "capsman": 0x88bb, "romon": 0x88bf, "lldp": 0x88cc,
		"homeplug-av": 0x88e1, "macsec": 0x88e5, "mvrp": 0x88f5, "packing-simple": 0x9000, "packing-compr": 0x9001,
		"loop-protect": 0x9003,
	}}
	// The numbers go up to 4294967295 in the syntax, and RouterOS stores another
	// number for a larger or a negative one.
	// RouterOS stores 2147483647 for a larger number, and 4294967294 for -2.
	ipProtocols = numberNames{max: math.MaxInt32, units: true, names: map[string]uint64{
		"icmp": 1, "igmp": 2, "ggp": 3, "ipencap": 4, "st": 5, "tcp": 6, "egp": 8, "pup": 12, "udp": 17, "hmp": 20,
		"xns-idp": 22, "rdp": 27, "iso-tp4": 29, "dccp": 33, "xtp": 36, "ddp": 37, "idpr-cmtp": 38, "ipv6-encap": 41,
		"ipv6-route": 43, "ipv6-frag": 44, "rsvp": 46, "gre": 47, "ipsec-esp": 50, "ipsec-ah": 51, "icmpv6": 58,
		"ipv6-nonxt": 59, "ipv6-opts": 60, "rspf": 73, "vmtp": 81, "ospf": 89, "ipip": 94, "etherip": 97, "encap": 98,
		"pim": 103, "vrrp": 112, "l2tp": 115, "sctp": 132, "udp-lite": 136,
	}}
	stpFlags = numberNames{max: math.MaxUint8, names: map[string]uint64{
		"topology-change": 1, "topology-change-ack": 128,
	}}
	stpTypes = numberNames{max: math.MaxUint8, names: map[string]uint64{"config": 0, "tcn": 128}}
)

// sameCurve is true for the two names of one elliptic curve: RouterOS 7.26
// calls prime256v1 secp256r1 and still takes the old name.
func sameCurve(_, old, new string, _ *schema.ResourceData) bool {
	name := func(s string) string {
		if s == "prime256v1" {
			return "secp256r1"
		}
		return s
	}
	return name(old) == name(new)
}

// PropVlanIdOrNoneRw is the VLAN of a wifi client: a number or none. The
// attribute was a number in a release; its resource goes through
// upgradeNumbersToStrings.
func PropVlanIdOrNoneRw(description string) *schema.Schema {
	return &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      description,
		ValidateFunc:     ValidationWholeNumber(1, 4095, "none"),
		DiffSuppressFunc: HexEqual,
	}
}

// upgradeNumbersToStrings adds a schema version to the resource r in which the
// attributes keys, numbers until then, are strings, so that they also take a
// word or a hexadecimal number. The upgraders r already has stay in front of it.
func upgradeNumbersToStrings(r *schema.Resource, keys ...string) *schema.Resource {
	return upgradeToStrings(r, schema.TypeInt, keys...)
}

// stateTypeStringsTo is the state type t with the strings among keys as numbers
// or bools, the type they had.
func stateTypeStringsTo(old schema.ValueType, t cty.Type, keys []string) cty.Type {
	was := cty.Number
	if old == schema.TypeBool {
		was = cty.Bool
	}
	if !t.IsObjectType() {
		return t
	}
	attrs := make(map[string]cty.Type, len(t.AttributeTypes()))
	for k, v := range t.AttributeTypes() {
		attrs[k] = v
	}
	for _, k := range keys {
		if attrs[k] == cty.String {
			attrs[k] = was
		}
	}
	return cty.Object(attrs)
}

// ipv4Network validates an IPv4 network of the bridge firewall, also with a `!` in front, or an empty text. It refuses
// what RouterOS 7.24.8, 7.25.3 and 7.26rc4 refuse there: an address without its length, or with zeros in front ("invalid
// value for argument").
type ipv4Network struct {
	first bool // also an address in the network that is not its first one: "bad source", "bad destination"
}

func (n ipv4Network) Validate(i any, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	if v == "" {
		return nil, nil
	}
	network, negated, ok := parseNetwork(v)
	if !ok || !network.Addr().Is4() {
		return nil, []error{fmt.Errorf("%s: %q is no IPv4 address with its length, such as 192.0.2.0/24 or 192.0.2.1/32", k, v)}
	}
	not := ""
	if negated {
		not = "!"
	}
	if !strings.Contains(v, "/") {
		return nil, []error{fmt.Errorf("%s: RouterOS needs the length of the network here: write %s/32 for the address %s", k, v, network.Addr())}
	}
	if n.first && network != network.Masked() {
		return nil, []error{fmt.Errorf("%s: RouterOS refuses %s, as the network starts at %s: write %s%s, or %s%s/32 for the address",
			k, v, network.Masked().Addr(), not, network.Masked(), not, network.Addr())}
	}
	return nil, nil
}
