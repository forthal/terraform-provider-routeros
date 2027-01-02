package routeros

import (
	"context"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*55",
    "disabled": "false",
    "listen-port": "13231",
    "mtu": "1420",
    "name": "wireguard1",
    "private-key": "gLP306E2BCZBeyZ0ILrS5Ubdg4VjkFYiWkg7HpKYM10=",
    "public-key": "HhbyDzG6loyFAsB040GvnOcRH1Ks+M44utp6REaWPxo=",
    "running": "true"
  }
*/

// wireguardPublicKeyDiff plans the public key as not known yet when the private one changes: RouterOS calculates it. What refers to
// it would otherwise keep the old one until the next apply.
func wireguardPublicKeyDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	old, now := d.GetChange("private_key")
	if d.Id() == "" || d.NewValueKnown("private_key") && (!d.HasChange("private_key") || SameX25519Key(now.(string), old.(string))) {
		return nil
	}
	return d.SetNewComputed("public_key")
}

// ResourceInterfaceWireguard https://help.mikrotik.com/docs/display/ROS/WireGuard
func ResourceInterfaceWireguard() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/interface/wireguard"),
		MetaId:           PropId(Id),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		"listen_port": {
			Type:         schema.TypeInt,
			Optional:     true,
			Computed:     true,
			Description:  "Port for WireGuard service to listen on for incoming sessions. Left out, RouterOS picks a free port.",
			ValidateFunc: validation.IntBetween(1, 65535),
		},
		KeyMtu:  PropMtuRw(),
		KeyName: PropNameForceNewRw,
		"private_key": {
			Type:      schema.TypeString,
			Computed:  true,
			Optional:  true,
			Sensitive: true,
			Description: "A base64 private key. If not specified, it will be automatically " +
				"generated upon interface creation. RouterOS hides that key from a user without the policy " +
				"`sensitive`, and the attribute is then empty. A new peer whose `preshared_key` refers to it gets no " +
				"key, without an error: to use the key elsewhere, set it in the configuration." + trimmedKeyWords,
			StateFunc:        trimmedKey,
			ValidateFunc:     validateTrimmedKey,
			DiffSuppressFunc: sameTrimmedKey,
		},
		"public_key": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "A base64 public key is calculated from the private key.",
		},
		KeyRunning: PropRunningRo,
		KeyVrf: {
			Type:     schema.TypeString,
			Optional: true,
			Description: "VRF whose routing table the WireGuard UDP socket uses to send and receive encrypted " +
				"packets. RouterOS reports it only when it is not `main`, so a change back to `main` made outside " +
				"Terraform does not show up in the plan.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		// The answer to an update over the API does not have the public key that RouterOS makes.
		UpdateContext: thenRead(DefaultUpdate(resSchema), DefaultRead(resSchema)),
		DeleteContext: DefaultDelete(resSchema),
		CustomizeDiff: wireguardPublicKeyDiff,
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Type:    ResourceInterfaceWireguardV0().CoreConfigSchema().ImpliedType(),
				Upgrade: stateMigrationNameToId(resSchema[MetaResourcePath].Default.(string)),
				Version: 0,
			},
		},

		Schema: resSchema,
	}
}
