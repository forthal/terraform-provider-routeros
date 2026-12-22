package routeros

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// Values that RouterOS reads back in another form than written. Each function
// compares the values only: an attribute that keeps the value of the router
// when it is left out takes it through NotUserProvidedOr. None takes an empty
// value of the router for a configured one, as the create would then send
// nothing (or an empty value, which RouterOS refuses).
//
// A value of two parts may be written without the second: 10M for 10M/5M, an
// address without its port or prefix length. RouterOS then sets only the first
// part. The second one of a new item is a default, and that of an existing item
// stays (measured on 7.25.3: 20M written over 10M/5M gives 20M/5M). So a value
// without the second part is compared with the first part only, as a part left
// out keeps the value of the router (ADR-0003 rule 8); any other comparison
// would show a change that no apply can remove.

// onlyFirstNote is for the descriptions of pairs.
const onlyFirstNote = " A single value sets only the first of the two, and the router keeps the second one it has: " +
	"write both to change it."

// readAs is for a value that RouterOS reads back as form makes it of the
// written one: hotspot as flash/hotspot.
func readAs(form func(string) string) schema.SchemaDiffSuppressFunc {
	return func(_, old, new string, _ *schema.ResourceData) bool {
		return old != "" && new != "" && (old == new || old == form(new))
	}
}

// addressPortEqual is for an IPv4 address and a port.
func addressPortEqual(_, old, new string, _ *schema.ResourceData) bool {
	address, _, _ := strings.Cut(old, ":")
	return old != "" && new != "" && (old == new || address == new)
}

// flashPathEqual is for a directory: on a router with a flash disk RouterOS
// reads hotspot back as flash/hotspot.
var flashPathEqual = readAs(func(s string) string { return "flash/" + s })

// prefixEqual is for one address with a prefix length.
func prefixEqual(_, old, new string, _ *schema.ResourceData) bool {
	if old == "" || new == "" {
		return false
	}
	if !strings.Contains(new, "/") {
		old, _, _ = strings.Cut(old, "/")
	}
	return normalizePrefix(old) == normalizePrefix(new)
}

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

// uploadDownloadEqual is for a pair of values, upload/download or rx/tx.
func uploadDownloadEqual(equal func(old, new string) bool) schema.SchemaDiffSuppressFunc {
	return func(_, old, new string, _ *schema.ResourceData) bool {
		oldFirst, oldSecond, isPair := strings.Cut(old, "/")
		newFirst, newSecond, found := strings.Cut(new, "/")
		return isPair && new != "" && equal(oldFirst, newFirst) && (!found || equal(oldSecond, newSecond))
	}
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
	queueRatesEqual = eitherEqual(BitsEqual, uploadDownloadEqual(sameBits))
	queueTimesEqual = eitherEqual(TimeEqual, uploadDownloadEqual(sameSeconds))
	queuePairEqual  = NotUserProvidedOr(uploadDownloadEqual(sameText))
)

// timeRangeEqual is for two times with a dash between them: 200s-600s is
// 3m20s-10m.
func timeRangeEqual(_, old, new string, _ *schema.ResourceData) bool {
	oldMin, oldMax, ok1 := strings.Cut(old, "-")
	newMin, newMax, ok2 := strings.Cut(new, "-")
	return old != "" && old == new || ok1 && ok2 && sameSeconds(oldMin, newMin) && sameSeconds(oldMax, newMax)
}

// timeOrNoneEqual is TimeValueEqual for a time that RouterOS reads back as
// none when it is zero.
func timeOrNoneEqual(_, old, new string, _ *schema.ResourceData) bool {
	zero := func(s string) string {
		if s == "none" {
			return "0s"
		}
		return s
	}
	return sameSeconds(zero(old), zero(new))
}

// macMaskEqual is for a list of MAC addresses: RouterOS reads one without a
// mask back with a full one (02:00:00:00:00:01/FF:FF:FF:FF:FF:FF).
var macMaskEqual = ListEqual(func(s string) string {
	address, mask, found := strings.Cut(s, "/")
	if !found {
		mask = "FF:FF:FF:FF:FF:FF"
	}
	return normalizeMac(address) + "/" + normalizeMac(mask)
})

func normalizeMac(s string) string {
	if m, err := net.ParseMAC(s); err == nil {
		return strings.ToUpper(m.String())
	}
	return s
}

// validateMacWithMask takes a MAC address, and one with a mask.
func validateMacWithMask(i interface{}, k string) ([]string, []error) {
	v, ok := i.(string)
	if !ok {
		return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
	}
	address, mask, found := strings.Cut(v, "/")
	_, errs := validation.IsMACAddress(address, k)
	if found {
		_, maskErrs := validation.IsMACAddress(mask, k)
		errs = append(errs, maskErrs...)
	}
	return nil, errs
}
