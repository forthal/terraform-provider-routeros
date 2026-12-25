package routeros

// macListEqual compares lists of MAC addresses in any of the forms RouterOS
// takes.
var macListEqual = ListEqual(func(s string) string {
	if mac, err := parseMac(s); err == nil {
		return mac.String()
	}
	return s
})
