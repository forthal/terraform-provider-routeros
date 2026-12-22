package routeros

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
  {
    "enabled": "true",
    "id": "00:00:00:00:00:00",
    "current-id": "02:00:00:00:00:01",
    "secrets": "first,second"
  }
*/

// romonSecretsDescription is what the lists of the RoMON service and of a
// port share.
const romonSecretsDescription = "The order matters: outgoing messages are hashed with the first secret, incoming " +
	"messages are accepted with any of them. `[]` removes the secrets, and RoMON then works without authentication; " +
	"leaving the attribute out does not change them on the router. RouterOS hides them from a user without the " +
	"policy `sensitive`: a change made on the router is then not detected."

// ResourceToolRomon https://help.mikrotik.com/docs/spaces/ROS/pages/8978569/RoMON
func ResourceToolRomon() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/tool/romon"),
		MetaId:           PropId(Id),
		// "id" is the ID of the resource in Terraform.
		MetaTransformSet: PropTransformSet("romon_id:id"),

		"current_id": {
			Type:     schema.TypeString,
			Computed: true,
			Description: "RoMON ID in use: `romon_id`, or the MAC address RouterOS picked from a port when " +
				"`romon_id` is not set.",
		},
		KeyEnabled: PropEnabled("Whether the RoMON service runs."),
		"romon_id": PropMacAddressRw("MAC address to use as the RoMON ID of this router (`id` in RouterOS). With "+
			"`00:00:00:00:00:00`, the default, RouterOS picks one from the ports.", false),
		"secrets": romonSecrets("Secrets that hash the RoMON messages, on ports without secrets of their own. " +
			romonSecretsDescription),
	}

	read := readAnew(resSchema, DefaultSystemRead(resSchema), "secrets")

	return &schema.Resource{
		Description: "The RoMON (Router Management Overlay Network) service of the router. The ports it uses are in " +
			"`routeros_tool_romon_port`. Destroying the resource leaves the service on the router as it is, running if it " +
			"was: set `enabled = false` first to stop it.",

		CreateContext: thenRead(resSchema, DefaultSystemCreate(resSchema), read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, DefaultSystemUpdate(resSchema), read),
		DeleteContext: DefaultSystemDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}
}

// romonSecrets is a list of RoMON secrets. It refuses an empty one: RouterOS
// takes secrets="" for no secrets, so an empty variable would turn the
// authentication off. The errors do not show the value, unlike those of
// ListElem.
func romonSecrets(description string) *schema.Schema {
	return &schema.Schema{
		Type:      schema.TypeList,
		Optional:  true,
		Sensitive: true,
		Elem: &schema.Schema{
			Type: schema.TypeString,
			ValidateFunc: func(i interface{}, k string) ([]string, []error) {
				switch v := i.(string); {
				case v == "":
					return nil, []error{fmt.Errorf("%s is empty: write [] to remove the secrets", k)}
				case strings.Contains(v, ","):
					return nil, []error{fmt.Errorf("%s holds a comma: write each secret as an element of its own, "+
						`["a", "b"] and not ["a,b"]`, k)}
				case strings.TrimSpace(v) != v:
					return nil, []error{fmt.Errorf("%s has a space around the secret, which RouterOS drops", k)}
				}
				return nil, nil
			},
		},
		Description:      description,
		DiffSuppressFunc: AlwaysPresentNotUserProvided,
	}
}
