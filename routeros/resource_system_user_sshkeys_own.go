package routeros

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// OpenSSH public key types; a key of another format has no comment to compare.
var sshKeyTypes = map[string]bool{
	"ssh-rsa":                            true,
	"ssh-dss":                            true,
	"ssh-ed25519":                        true,
	"ecdsa-sha2-nistp256":                true,
	"ecdsa-sha2-nistp384":                true,
	"ecdsa-sha2-nistp521":                true,
	"sk-ssh-ed25519@openssh.com":         true,
	"sk-ecdsa-sha2-nistp256@openssh.com": true,
}

// sshKeyComment returns the comment of an OpenSSH public key ("type body
// comment"): everything after the body, as written but for the spaces at its
// ends. It returns "" for a key without a comment or of another format.
func sshKeyComment(key string) string {
	next := func(s string) (string, string) {
		s = strings.TrimLeftFunc(s, unicode.IsSpace)
		if i := strings.IndexFunc(s, unicode.IsSpace); i >= 0 {
			return s[:i], s[i:]
		}
		return s, ""
	}
	keyType, rest := next(key)
	if !sshKeyTypes[keyType] {
		return ""
	}
	_, rest = next(rest)
	return strings.TrimSpace(rest)
}

// RouterOS 7.25 takes info from the key's comment when the key has one and
// ignores the info it is given, so a different info would replace the key on
// every apply. The key is sensitive, so the error does not quote its comment.
func sshKeyInfoConflict(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	info := d.GetRawConfig().GetAttr("info")
	if info.IsNull() || !info.IsKnown() || !d.NewValueKnown("key") {
		return nil
	}
	if comment := sshKeyComment(d.Get("key").(string)); comment != "" && comment != info.AsString() {
		return fmt.Errorf("info %q differs from the comment of key: RouterOS uses the comment of a key as its info "+
			"and ignores info; remove the comment from key or leave info out", info.AsString())
	}
	return nil
}
