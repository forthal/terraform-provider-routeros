package routeros

import (
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*1",
    "disabled": "false",
    "hkdf-hash": "sha256",
    "hkdf-secret": "00112233445566778899AABBCCDDEEFF00112233445566778899AABBCCDDEEFF",
    "key-size": "128",
    "name": "hkdf1",
    "type": "hkdf"
  },
  {
    ".id": "*2",
    "disabled": "false",
    "key-size": "128",
    "name": "qkd1",
    "qkd-address": "192.0.2.2",
    "qkd-cache-size": "8",
    "qkd-cache-state": "0",
    "qkd-certificate": "client-cert",
    "qkd-kme-id": "kme1",
    "qkd-peer-sae-id": "sae1",
    "qkd-total-keys-received": "0",
    "type": "qkd"
  }
*/

// ResourceSystemKeymatProvider https://help.mikrotik.com/docs/display/ROS/Key+material+provider
func ResourceSystemKeymatProvider() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/system/keymat-provider"),
		MetaId:           PropId(Id),
		// Counters.
		MetaSkipFields: PropSkipFields("qkd_cache_state", "qkd_total_keys_received"),

		KeyDisabled: PropDisabledRw,
		"hkdf_hash": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Hash of the HKDF key derivation: `sha256` or `sha512`.",
			ValidateFunc:     validation.StringInSlice([]string{"sha256", "sha512"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"hkdf_secret": {
			Type:      schema.TypeString,
			Optional:  true,
			Sensitive: true,
			Description: "Secret the HKDF keys are derived from: 64 hexadecimal digits (32 bytes) or more. " +
				"RouterOS hides it from a user without the policy `sensitive`: a change made on the router is then not " +
				"detected. Leaving the attribute out does not change the secret on the router. It can only be replaced by " +
				"another one, not removed.",
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^([[:xdigit:]]{2}){32,}$`),
				"expected 64 hexadecimal digits (32 bytes) or more, an even number of them"),
			// RouterOS reads it back in upper case.
			DiffSuppressFunc: NotUserProvidedOr(func(_, old, new string, _ *schema.ResourceData) bool {
				return strings.EqualFold(old, new)
			}),
		},
		"key_size": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Size of the generated keys in bits, a multiple of 8.",
			ValidateFunc:     validation.All(validation.IntAtLeast(8), validation.IntDivisibleBy(8)),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyName: PropName("Name of the key material provider."),
		"qkd_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Address of the KME (key management entity) device.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"qkd_cache_size": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Number of unused keys to keep in the cache.",
			ValidateFunc:     validation.IntAtLeast(0),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"qkd_certificate": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Certificate the router shows to the KME device; it holds the SAE ID of the router. RouterOS " +
				"requires one for `type = \"qkd\"`; `none` stands for no certificate.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"qkd_kme_id": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "ID of the KME, the same as in the TLS certificate of the KME device.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"qkd_peer_sae_id": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "SAE (secure application entity) ID of the peer.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"type": {
			Type:     schema.TypeString,
			Required: true,
			Description: "Where the keys come from: `hkdf` derives them on the router, `qkd` takes them from a QKD " +
				"(quantum key distribution) device.",
			ValidateFunc: validation.StringInSlice([]string{"hkdf", "qkd"}, false),
			// The values of the other type, such as the secret, must not go along.
			ForceNew: true,
		},
	}

	read := readAnew(resSchema, DefaultRead(resSchema), "hkdf_secret")

	return &schema.Resource{
		Description: "A provider of key material (`/system/keymat-provider`), which derives keys on the router or " +
			"takes them from a QKD device.",

		CreateContext: thenRead(resSchema, DefaultCreate(resSchema), read),
		ReadContext:   read,
		UpdateContext: thenRead(resSchema, DefaultUpdate(resSchema), read),
		DeleteContext: DefaultDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: importStatic(resSchema),
		},

		Schema: resSchema,
	}
}
