package routeros

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
  {
    ".id": "*1",
    "RSA":"true",
    "bits":"2048",
	"fingerprint": "SHA256:ABCD..."
    "key-owner":"admin",
    "key-type":"rsa",
    "user":"admin"
  }
*/

// https://help.mikrotik.com/docs/display/ROS/User#User-SSHKeys
func ResourceUserSshKeys() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/user/ssh-keys"),
		MetaId:           PropId(Id),
		MetaTransformSet: PropTransformSet("rsa: RSA"),

		// RouterOS cannot change a key (/user/ssh-keys has no set), so every
		// argument replaces it.
		"user": {
			Type:        schema.TypeString,
			Required:    true,
			ForceNew:    true,
			Description: "username to which the SSH key is assigned. Changing it replaces the key.",
		},
		KeyComment: {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Description: "Changing it replaces the key.",
		},
		"key": {
			Type:        schema.TypeString,
			Required:    true,
			ForceNew:    true,
			Sensitive:   true,
			Description: "key",
		},
		"rsa": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: "key type is rsa",
		},
		"bits": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "key length",
		},
		"key_type": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "key type",
		},
		"info": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true,
			ForceNew: true,
			Description: "Free-text label of the key. RouterOS 7.25 and later take it; earlier releases only report it. " +
				"A key with a comment gets the comment as its info, so with such a key info can only repeat the comment. " +
				"RouterOS cannot change a key, so changing it replaces the key.",
		},
		"key_owner": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "SSH key owner",
		},
		"fingerprint": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "SSH key fingerprint",
		},
	}

	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   identityRead(resSchema, sshKeyIdentityCheck),
		UpdateContext: identityUpdate(resSchema, sshKeyIdentityCheck),
		DeleteContext: identityDelete(resSchema, sshKeyIdentityCheck),
		CustomizeDiff: sshKeyInfoConflict,

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}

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
