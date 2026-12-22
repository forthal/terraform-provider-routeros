package routeros

import (
	"fmt"
	"slices"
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
	"messages are accepted with any of them. An empty string (`\"\"`) stands for messages without a hash: as the " +
	"first of several values it keeps the outgoing messages unhashed while the other secrets are already accepted. " +
	"`[]` removes the secrets; leaving the attribute out does not change them on the router."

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

	return &schema.Resource{
		Description: "The RoMON (Router Management Overlay Network) service of the router. The ports it uses are in " +
			"`routeros_tool_romon_port`.",

		CreateContext: DefaultSystemCreate(resSchema),
		ReadContext:   DefaultSystemRead(resSchema),
		UpdateContext: DefaultSystemUpdate(resSchema),
		DeleteContext: DefaultSystemDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}
}

// romonSecrets is a list of RoMON secrets. Unlike ListElem it takes an empty
// value, which has a meaning of its own next to another secret.
func romonSecrets(description string) *schema.Schema {
	return &schema.Schema{
		Type:      schema.TypeList,
		Optional:  true,
		Sensitive: true,
		Elem: &schema.Schema{
			Type: schema.TypeString,
			ValidateFunc: func(i interface{}, k string) ([]string, []error) {
				// The value is a secret, so the errors do not show it.
				switch v := i.(string); {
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
		DiffSuppressFunc: NotUserProvidedOr(romonSecretsEqual),
	}
}

// romonSecretsEqual takes [""] for []: both mean messages without a hash, and
// RouterOS reads [""] back as an empty list.
func romonSecretsEqual(k, old, new string, d *schema.ResourceData) bool {
	attr, _, _ := strings.Cut(k, ".")
	if !configuredAndKnown(d, attr) {
		return false
	}
	o, n := d.GetChange(attr)
	secrets := func(v interface{}) []string {
		if l := normalizedList(v, func(s string) string { return s }); !slices.Equal(l, []string{""}) {
			return l
		}
		return []string{}
	}
	return slices.Equal(secrets(o), secrets(n))
}
