package routeros

import "testing"

// RouterOS refuses the others, and only in the apply.
func TestCertificateCrlUrl(t *testing.T) {
	for v, want := range map[string]bool{
		"http://crl.example.com/company.crl": true, "https://crl.example.com/company.crl": false, "ldap://crl.example.com/": false, "crl.example.com": false, "": false,
	} {
		if _, errs := ResourceCertificateCrl().Schema["url"].ValidateFunc(v, "url"); (len(errs) == 0) != want {
			t.Errorf("%q: %v", v, errs)
		}
	}
}
