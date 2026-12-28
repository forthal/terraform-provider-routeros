package routeros

import (
	"strings"
	"testing"
)

func TestHostKey(t *testing.T) {
	const (
		kind = "ssh-ed25519 "
		key  = "AAAAC3NzaC1lZDI1NTE5AAAAIFtunioSbWUyw11NNTUijcyfeco9dYLLVdnrUF1UHb1a"
		// The same key with another last byte.
		other = "AAAAC3NzaC1lZDI1NTE5AAAAIFtunioSbWUyw11NNTUijcyfeco9dYLLVdnrUF1UHb1b"
	)
	for v, ok := range map[string]bool{
		kind + key: true, kind + key + "\n": true, kind + key + " root@server\r\n": true, kind + key + " a comment with spaces": true, kind + key + "\troot@server": true,
		" " + kind + key: false, "ssh-ed25519  " + key: false, "ssh-rsa " + key: false, key: false, kind: false, "": false,
		kind + key + "\n" + kind + other: false, "server " + kind + key: false, "ssh-ed25519\t" + key: false, "ssh-ed25519 \t" + key: false, kind + key[:9]: false, kind + "AAAA": false,
	} {
		if _, errs := validateHostKey(v, "key"); (len(errs) == 0) != ok {
			t.Errorf("validateHostKey(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
	for v, says := range map[string]string{"ssh-ed25519\t" + key: "needs one space", "ssh-ed25519  " + key: "needs one space", kind: "has no key behind the type"} {
		if _, errs := validateHostKey(v, "key"); len(errs) != 1 || !strings.Contains(errs[0].Error(), says) {
			t.Errorf("validateHostKey(%q): %v, want %q", v, errs, says)
		}
	}
	for _, tt := range []struct {
		old, new string
		want     bool
	}{
		{kind + key, kind + key + " root@server\n", true},
		{kind + key + " root@server\n", kind + key, true},
		{kind + key + " old", kind + key + " new", true},
		{kind + key, kind + key + "\troot@server", true},
		{kind + key, kind + other, false},
		{kind + key, "ssh-rsa " + key, false},
		{"", kind + key, false},
		{"", "", false},
	} {
		if got := hostKeyEqual("", tt.old, tt.new, nil); got != tt.want {
			t.Errorf("hostKeyEqual(%q, %q) is %t", tt.old, tt.new, got)
		}
	}
}
