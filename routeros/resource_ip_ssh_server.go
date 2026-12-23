package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
{
  "allow-none-crypto": "false",
  "always-allow-password-login": "false",
  "forwarding-enabled": "no",
  "host-key-size": "2048",
  "strong-crypto": "false"
}
*/

// https://help.mikrotik.com/docs/display/ROS/SSH#SSH-SSHServer
func ResourceIpSSHServer() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/ssh"),
		MetaId:           PropId(Id),

		"allow_none_crypto": {
			Type:        schema.TypeBool,
			Optional:    true,
			Deprecated:  DeprecatedInfo("7.17"),
			Description: "Whether to allow connection if cryptographic algorithms are set to none.",
		},
		"always_allow_password_login": {
			Type:     schema.TypeBool,
			Optional: true,
			Computed: true,
			Deprecated: "RouterOS 7.21 replaced this parameter with `password_authentication`; `true` means " +
				"`yes` and `false` means `yes-if-no-key`.",
			Description: "Whether to allow password login at the same time when public key authorization is " +
				"configured for a user. Use `password_authentication` instead: `true` sets `yes`, `false` sets " +
				"`yes-if-no-key`.",
			ConflictsWith: []string{"password_authentication"},
		},
		"ciphers": {
			Type:             schema.TypeList,
			Optional:         true,
			MinItems:         1,
			Elem:             ListElem("3des-cbc", "aes-cbc", "aes-ctr", "aes-gcm", "auto", "null"),
			Description:      "SSH ciphers to allow, in the order the router offers them.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"forwarding_enabled": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Allows to control which SSH forwarding method to allow:" +
				"\n  * no - SSH forwarding is disabled;" +
				"\n  * local - Allow SSH clients to originate connections from the server(router), this setting controls also dynamic forwarding;" +
				"\n  * remote - Allow SSH clients to listen on the server(router) and forward incoming connections;" +
				"\n  * both - Allow both local and remote forwarding methods.",
			ValidateFunc:     validation.StringInSlice([]string{"both", "local", "no", "remote"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"host_key_fingerprint": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Fingerprint of the SSH host key.",
		},
		"host_key_size": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "RSA key size when host key is being regenerated.",
			ValidateFunc:     validation.IntInSlice([]int{1024, 1536, 2048, 4096, 8192}),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"host_key_type": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Select host key type.",
			ValidateFunc:     validation.StringInSlice([]string{"rsa", "ed25519", "secp256r1", "secp384r1", "secp521r1"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"known_hosts_trusted_subnets": {
			Type:             schema.TypeSet,
			Optional:         true,
			Elem:             ListElem(),
			Description:      "RouterOS `known-hosts-trusted-subnets` setting. RouterOS 7.25+.",
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual),
		},
		"known_hosts_validation": {
			Type:        schema.TypeBool,
			Optional:    true,
			Computed:    true,
			Description: "RouterOS `known-hosts-validation` setting. RouterOS 7.25+.",
		},
		"password_authentication": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true,
			Description: "Password login: `yes` (always), `yes-if-no-key` (only for users without a public " +
				"key) or `no` (never).",
			ValidateFunc:  validation.StringInSlice([]string{"yes", "yes-if-no-key", "no"}, false),
			ConflictsWith: []string{"always_allow_password_login"},
		},
		"publickey_authentication_options": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "Sets public key authentication options." +
				"\nThe touch-required option causes public key authentication using a FIDO authenticator " +
				"algorithm to always require the signature to attest that a physically present user explicitly" +
				"confirmed the authentication (usually by touching the authenticator)." +
				"\nThe verify-required option requires a FIDO key signature attest that the user was verified, e.g. via a PIN.",
			ValidateFunc:     validation.StringInSlice([]string{"none", "touch-required", "verify-required"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"strong_crypto": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Use stronger encryption.",
		},
	}

	return upgradeStringsToLists(&schema.Resource{
		CreateContext: DefaultSystemCreate(resSchema),
		ReadContext:   DefaultSystemRead(resSchema),
		UpdateContext: DefaultSystemUpdate(resSchema),
		DeleteContext: DefaultSystemDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}, "ciphers", "known_hosts_trusted_subnets")
}
