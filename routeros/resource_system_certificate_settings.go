package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    "builtin-trust-store": "default",
    "crl-download": "false",
    "crl-store": "ram",
    "crl-use": "false",
    "current-defaults": "fetch,mqtt,email,netwatch,container,lora,wiliot,dns,www,reverse-proxy"
  }
*/

// ResourceSystemCertificateSettings https://help.mikrotik.com/docs/spaces/ROS/pages/2555969/Certificates
func ResourceSystemCertificateSettings() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/certificate/settings"),
		MetaId:           PropId(Id),

		"builtin_trust_store": {
			// RouterOS sorts the services and drops duplicates.
			Type:     schema.TypeSet,
			Optional: true,
			MinItems: 1, // "untrusted" is the word for no services
			Elem: ListElem("all", "default", "untrusted",
				"api", "capsman", "container", "dns", "dot1x", "email", "fetch", "ipsec", "logging", "lora", "mqtt",
				"netwatch", "openflow", "ovpn", "radius", "reverse-proxy", "sstp", "tr069", "userman", "wiliot",
				"wpa-eap", "www"),
			Description: "Services that trust the certificate authorities built into RouterOS: names of services, or " +
				"one of `all`, `default` (the services in `current_defaults`) and `untrusted` (none) alone.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"crl_download": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Whether to download certificate revocation lists (CRL) and keep them up to date.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"crl_store": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Where the revocation lists are kept: `ram` or `system`.",
			ValidateFunc:     validation.StringInSlice([]string{"ram", "system"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"crl_use": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Whether to check the revocation lists when a chain of certificates is validated.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		// An argument of set as well, but RouterOS takes a value and changes nothing; the manual calls it read-only.
		"current_defaults": {
			Type:     schema.TypeSet,
			Computed: true,
			Elem:     &schema.Schema{Type: schema.TypeString},
			Description: "Services that trust the built-in authorities with `builtin_trust_store = [\"default\"]`. " +
				"RouterOS reports them only with that value.",
		},
	}

	return &schema.Resource{
		Description: "Settings of the certificate store (`/certificate/settings`): the certificate authorities built " +
			"into RouterOS and the use of revocation lists.",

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
