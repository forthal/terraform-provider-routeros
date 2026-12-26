package routeros

import (
	"context"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Values that RouterOS reads back in another form than written. Each function
// compares the values only: an attribute that keeps the value of the router
// when it is left out takes it through NotUserProvidedOr. None takes an empty
// value of the router for a configured one, as the create would then send
// nothing (or an empty value, which RouterOS refuses).
//
// A value of two parts may be written without the second: 10M for 10M/0, an
// address without its port or prefix length. RouterOS gives a new item the
// default for it, and leaves the one of an existing item (measured on 7.25.3:
// 20M written over 10M/5M gives 20M/5M). A shortForm means the same in both
// cases: the plan compares the value with its default, and sendFull writes it. In
// a list, each entry is such a value: RouterOS gives the first entry without a
// mask the mask that the first one had.

// shortForm is a value that may be written without its second part.
type shortForm struct {
	full  func(string) string // with the second part that a new item gets
	equal func(old, new string) bool
}

func (f shortForm) suppress(_, old, new string, _ *schema.ResourceData) bool {
	return old != "" && new != "" && f.equal(f.full(old), f.full(new))
}

// pairOf is for upload/download or rx/tx.
func pairOf(second string, equal func(old, new string) bool) shortForm {
	return shortForm{
		full: func(s string) string {
			if strings.ContainsAny(s, "/,") {
				return s
			}
			return s + "/" + second
		},
		equal: func(old, new string) bool {
			oldFirst, oldSecond, _ := strings.Cut(old, "/")
			newFirst, newSecond, _ := strings.Cut(new, "/")
			return equal(oldFirst, newFirst) && equal(oldSecond, newSecond)
		},
	}
}

// rateForBoth is for a rate limit of a user, where one rate is for both directions: RouterOS
// reads 64000 back as 64k/64k (7.24.8, 7.25.3 and 7.26rc4, /ip/socks/users).
func rateForBoth() shortForm {
	f := pairOf("", sameBits)
	f.full = func(s string) string {
		if strings.ContainsAny(s, "/, ") {
			return s
		}
		return s + "/" + s
	}
	return f
}

// afterColon is for an IPv4 address and a port, and for a type and a code of ICMP.
func afterColon(second string) shortForm {
	return shortForm{
		full: func(s string) string {
			if strings.Contains(s, ":") {
				return s
			}
			return s + ":" + second
		},
		equal: sameText,
	}
}

// The values of a new item were measured on 7.25.3; the port of the sniffer is
// the one that an export leaves out, and bandwidth what the ports have that
// nobody has changed.
var (
	addressForm    = shortForm{full: normalizePrefix, equal: sameText}
	bandwidthPair  = pairOf("unlimited", sameText)
	hotspotProxy   = afterColon("0")
	pppQueues      = pairOf("default-small", sameText)
	snifferServer  = afterColon("37008")
	ratesPair      = pairOf("0", sameBits)
	timesPair      = pairOf("0s", sameSeconds)
	bothRates      = rateForBoth()
	queueShortForm = map[string]shortForm{
		"bucket_size":     pairOf("0.1", sameText),
		"burst_limit":     ratesPair,
		"burst_threshold": ratesPair,
		"burst_time":      timesPair,
		"limit_at":        ratesPair,
		"max_limit":       ratesPair,
		"priority":        pairOf("8", sameText),
		"queue":           pairOf("default-small", sameText),
	}
)

// icmpType is for a type of ICMP without a code. It matches every code, as 3:0-255 does, and !3 matches what !3:0-255
// does: rules of the filter counted the same packets, for IPv4 and IPv6. A new rule keeps 3 as it is, and one that has
// had a code keeps the code, also after an unset: 3 over 3:1 gives 3:1, and 0 gives 0:1, in the eight menus. All of it
// is measured, on 7.24.8, 7.25.3 and 7.26rc4. So an update sends the codes. 3 and 3:0 are two rules, and the plan
// shows that.
var icmpType = afterColon("0-255")

// secondNote is for the descriptions of pairs.
func secondNote(second string) string {
	return " A single value is the first of the two, and the second is `" + second + "` then."
}

// sendFull has write send the short forms with their second part.
func sendFull(forms map[string]shortForm, write crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		for name, form := range forms {
			if staysLeftOut(d, name) {
				continue
			}
			var full interface{}
			switch v := d.Get(name).(type) {
			case string:
				if v == "" || form.full(v) == v {
					continue
				}
				full = form.full(v)
			case *schema.Set:
				if v.Len() == 0 {
					continue
				}
				full = normalizedList(v, form.full)
			}
			if err := d.Set(name, full); err != nil {
				return diag.FromErr(err)
			}
		}
		return write(ctx, d, m)
	}
}

// readAs is for a value that RouterOS reads back as form makes it of the
// written one: hotspot as flash/hotspot.
func readAs(form func(string) string) schema.SchemaDiffSuppressFunc {
	return func(_, old, new string, _ *schema.ResourceData) bool {
		return old != "" && new != "" && (old == new || old == form(new))
	}
}

// flashPathEqual is for a directory: on a router with a flash disk RouterOS
// reads hotspot back as flash/hotspot.
var flashPathEqual = readAs(func(s string) string { return "flash/" + s })

// addressRangeEqual is for a range of IPv6 addresses: RouterOS reads one
// address back as a range without an end (2001:db8::1-).
func addressRangeEqual(_, old, new string, _ *schema.ResourceData) bool {
	norm := func(s string) string {
		first, last, _ := strings.Cut(s, "-")
		return normalizeAddress(first) + "-" + normalizeAddress(last)
	}
	return old != "" && new != "" && norm(old) == norm(new)
}

func normalizeAddress(s string) string {
	if a, err := netip.ParseAddr(s); err == nil {
		return a.String()
	}
	return s
}

func eitherEqual(a, b schema.SchemaDiffSuppressFunc) schema.SchemaDiffSuppressFunc {
	return func(k, old, new string, d *schema.ResourceData) bool {
		return a(k, old, new, d) || b(k, old, new, d)
	}
}

func sameText(old, new string) bool { return old == new }

// sameBits compares rates: 10M and 10000000.
func sameBits(old, new string) bool {
	if old == new {
		return true
	}
	o, err1 := ParseBitValues(old)
	n, err2 := ParseBitValues(new)
	return err1 == nil && err2 == nil && o == n
}

func sameSeconds(old, new string) bool { return sameTime(old, new, time.Second) }

// The pairs of a simple queue: left out, they keep the value of the router.
var (
	queueRatesEqual = eitherEqual(BitsEqual, ratesPair.suppress)
	queueTimesEqual = eitherEqual(TimeEqual, timesPair.suppress)
)

// timeRangeEqual is for two times with a dash between them: 200s-600s is
// 3m20s-10m.
func timeRangeEqual(_, old, new string, _ *schema.ResourceData) bool {
	oldMin, oldMax, ok1 := strings.Cut(old, "-")
	newMin, newMax, ok2 := strings.Cut(new, "-")
	return old != "" && old == new || ok1 && ok2 && sameSeconds(oldMin, newMin) && sameSeconds(oldMax, newMax)
}

// timeOrWordEqual is TimeValueEqual for a time that RouterOS reads back as
// word (none, unspecified) when it is zero. An empty text in the configuration
// is zero, too, as RouterOS takes it (7.25.3).
func timeOrWordEqual(word string) schema.SchemaDiffSuppressFunc {
	zero := func(s string) string {
		if s == word || s == "" {
			return "0s"
		}
		return s
	}
	return func(_, old, new string, _ *schema.ResourceData) bool {
		return old == new || old != "" && sameSeconds(zero(old), zero(new))
	}
}

// zeroReadAs is for a value that is no time, and that RouterOS reads back as word
// when it is written as 0: the vendor 0 is standard. A time has more than one
// zero (0s, 00:00:00): timeOrWordEqual.
func zeroReadAs(word string) schema.SchemaDiffSuppressFunc {
	return readAs(func(s string) string {
		if s == "0" {
			return word
		}
		return s
	})
}

// macForm is for a MAC address with a mask: without one, a new address gets a
// full one (02:00:00:00:00:01/FF:FF:FF:FF:FF:FF).
var macForm = shortForm{
	full: func(s string) string {
		address, mask, found := strings.Cut(s, "/")
		if !found {
			mask = "FF:FF:FF:FF:FF:FF"
		}
		return normalizeMac(address) + "/" + normalizeMac(mask)
	},
	equal: sameText,
}

var macMaskEqual = ListEqual(macForm.full)

// macListEqual is for a list of MAC addresses without masks.
var macListEqual = ListEqual(normalizeMac)

// normalizeMac writes a MAC address as RouterOS reads it back, also one behind
// "!" and one with a mask.
func normalizeMac(s string) string {
	if rest, ok := strings.CutPrefix(s, "!"); ok {
		return "!" + normalizeMac(rest)
	}
	if address, mask, ok := strings.Cut(s, "/"); ok {
		return normalizeMac(address) + "/" + normalizeMac(mask)
	}
	if m, err := parseMac(s); err == nil {
		return strings.ToUpper(m.String())
	}
	return s
}

// parseMac reads a MAC address in the forms RouterOS takes (measured on 7.25.3),
// with a colon, a dash or a dot between its parts: six of one or two digits, three
// of four, two of six, or all twelve digits without one. RouterOS also takes
// shorter ones and fills them up (200:0:10a is 20:00:00:00:10:0A): those are more
// likely a mistake, so they are none here.
func parseMac(s string) (net.HardwareAddr, error) {
	parts := []string{s}
	if i := strings.IndexAny(s, ":-."); i >= 0 {
		parts = strings.Split(s, s[i:i+1])
	}
	digits, ok := map[int]int{1: 12, 2: 6, 3: 4, 6: 2}[len(parts)]
	if !ok {
		return net.ParseMAC(s) // not one of 6 bytes, or an error
	}
	for i, part := range parts {
		if len(parts) == 6 && len(part) == 1 {
			parts[i] = "0" + part
		} else if len(part) != digits {
			return net.ParseMAC(s) // not one of 6 bytes, or an error
		}
	}
	b, err := hex.DecodeString(strings.Join(parts, ""))
	return b, err
}

// validateMac takes a MAC address in the forms RouterOS takes, unlike
// validation.IsMACAddress, which also takes one of 8 or 20 bytes.
func validateMac(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %q to be string", k)}
	}
	if mac, err := parseMac(v); err != nil || len(mac) != 6 {
		return nil, []error{fmt.Errorf("expected %q to be a MAC address of 6 bytes, got %v", k, i)}
	}
	return nil, nil
}

// validateMacFilter takes a MAC address, one with a mask, and either behind "!",
// as the filters of the sniffer do.
func validateMacFilter(i interface{}, k string) ([]string, []error) {
	if v, ok := i.(string); ok {
		i = strings.TrimPrefix(v, "!")
	}
	return validateMacWithMask(i, k)
}

// validateMacWithMask takes a MAC address, and one with a mask.
func validateMacWithMask(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	address, mask, found := strings.Cut(v, "/")
	_, errs := validateMac(address, k)
	if found {
		_, maskErrs := validateMac(mask, k)
		errs = append(errs, maskErrs...)
	}
	return nil, errs
}

// ValidationMacAddress takes a MAC address, also behind "!", as the matchers of
// the firewall do.
func ValidationMacAddress(i interface{}, k string) ([]string, []error) {
	if v, ok := i.(string); ok {
		i = strings.TrimPrefix(v, "!")
	}
	return validateMac(i, k)
}

// ValidationMacAddressWithMask takes a MAC address with a mask, also behind
// "!", as the bridge filter does. RouterOS refuses one without a mask there.
func ValidationMacAddressWithMask(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	v = strings.TrimPrefix(v, "!")
	if !strings.Contains(v, "/") {
		return nil, []error{fmt.Errorf("expected %s to have a mask, such as 02:00:00:00:00:01/FF:FF:FF:FF:FF:FF for "+
			"one address, got %q", k, i)}
	}
	return validateMacWithMask(v, k)
}
