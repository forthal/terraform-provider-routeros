package routeros

import (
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

		"user": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "username to which the SSH key is assigned.",
		},
		KeyComment: PropCommentRw,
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
		ReadContext:   identityRead(resSchema, sshKeyIdentity),
		UpdateContext: identityUpdate(resSchema, sshKeyIdentity),
		DeleteContext: identityDelete(resSchema, sshKeyIdentity),

		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}
