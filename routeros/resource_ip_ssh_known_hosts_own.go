package routeros

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// hostKey splits the text of a .pub file into the type and the key, without the comment behind them. RouterOS wants a
// space behind the type, and takes any white space in front of the comment (7.25.3 and 7.26rc4).
func hostKey(s string) (kind, key string) {
	kind, rest, _ := strings.Cut(strings.TrimSpace(s), " ")
	if i := strings.IndexFunc(rest, unicode.IsSpace); i >= 0 {
		rest = rest[:i]
	}
	return kind, rest
}

func hostKeyEqual(_, old, new string, _ *schema.ResourceData) bool {
	oldKind, oldKey := hostKey(old)
	newKind, newKey := hostKey(new)
	return oldKey != "" && oldKind == newKind && oldKey == newKey
}

// validateHostKey reads the key as OpenSSH writes it: the type, one space, and the base64 of a key that begins with the
// length of its type and the type.
func validateHostKey(i interface{}, k string) ([]string, []error) {
	v, _ := i.(string)
	wrong := func(what string) ([]string, []error) {
		return nil, []error{fmt.Errorf("%s %s: it has to be the text of the .pub file of the server, one line such as "+
			"ssh-ed25519 AAAA... root@server", k, what)}
	}
	if strings.TrimLeft(v, " \t\r\n") != v {
		return wrong("begins with a space or a line break")
	}
	if strings.Contains(strings.TrimSpace(v), "\n") {
		return wrong("has more than one line")
	}
	kind, key := hostKey(v)
	if key == "" && len(strings.Fields(v)) > 1 {
		return wrong("needs one space between the type and the key, and nothing else")
	}
	blob, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(blob) < 4 {
		return wrong("has no key behind the type")
	}
	n := binary.BigEndian.Uint32(blob)
	if uint64(n) > uint64(len(blob)-4) || string(blob[4:4+n]) != kind {
		return wrong(fmt.Sprintf("says %q, and the key is of another type", kind))
	}
	return nil, nil
}
