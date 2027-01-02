package routeros

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const (
	wireguardKeyAuto = "auto" // RouterOS generates a key at each write of it
	wireguardKeyNone = "none"
)

const wireguardPeersPath = "/interface/wireguard/peers"

// twinIsKey refuses the words in the write-only twin of a key. The resource knows what they do from the old key and from the plan,
// and neither has anything of a twin.
func twinIsKey(v interface{}, k string) ([]string, []error) {
	if key := trimmedKey(v); key == wireguardKeyAuto || key != "" && noWireguardKey(key) {
		return nil, []error{fmt.Errorf("%s takes only a key: write auto or none into %s", k, strings.TrimSuffix(k, writeOnlySuffix))}
	}
	return nil, nil
}

// noWireguardKey tells whether the value of a key of a peer means that it has
// none. RouterOS calculates with a key of zeros where it does not take the
// value for a key; the second one is what it makes of that.
func noWireguardKey(v string) bool {
	switch v {
	case "", wireguardKeyNone, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEA=":
		return true
	}
	return false
}

// trimmedKey is a private or a public key without the white space around it, such
// as the end of the line in a file. RouterOS reads the key back without it. It
// keeps the one around a preshared key (measured on 7.25.3).
func trimmedKey(v interface{}) string { return strings.TrimSpace(v.(string)) }

// sameTrimmedKey compares the private keys without the white space, which is in the state
// of a release up to 2.14.0 where RouterOS hides the key from the login. Two
// empty ones are no match: the plan of a new interface has to say that
// RouterOS makes the key. The generated resources use it for every private key.
func sameTrimmedKey(_, old, new string, _ *schema.ResourceData) bool {
	return old != "" && (trimmedKey(old) == trimmedKey(new) || SameX25519Key(trimmedKey(old), trimmedKey(new)))
}

// SameX25519Key tells whether two private keys are the same number: X25519 sets five of
// the bits itself (RFC 7748, 5), and RouterOS shows a key of WireGuard with any bits at
// first, and with those from the next change of the item on (measured on 7.24.8, 7.25.3
// and 7.26rc4).
func SameX25519Key(a, b string) bool {
	clamp := func(s string) string {
		k, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(k) != KeyLen {
			return ""
		}
		k[0] &= 248
		k[31] = k[31]&127 | 64
		return string(k)
	}
	return clamp(a) != "" && clamp(a) == clamp(b)
}

// validateTrimmedKey refuses white space alone, such as a file with only a line
// break: trimmedKey makes "" of it, which is no key. The message does not have
// the value, which may be a secret.
func validateTrimmedKey(v interface{}, k string) ([]string, []error) {
	if v.(string) != "" && trimmedKey(v) == "" {
		return nil, []error{fmt.Errorf("%s has only white space, want a base64 key", k)}
	}
	return nil, nil
}

// validatePeerPrivateKey refuses a private key of a peer that is none. RouterOS
// takes any text for it (measured on 7.25.3): it stores an empty key and
// calculates the public one from zeros. A key that is not written as WireGuard
// does, such as one with a blank in it or text after it, it reads back in
// another form, and every plan would show a change. A text that is no key it
// refuses itself for the key of an interface and for the other keys of a peer.
// The message does not have the value, which may be a secret.
func validatePeerPrivateKey(v interface{}, k string) ([]string, []error) {
	if _, errs := validateTrimmedKey(v, k); len(errs) > 0 {
		return nil, errs
	}
	key := trimmedKey(v)
	if key == wireguardKeyAuto || noWireguardKey(key) || isHidden(key) { // hiddenSecretError refuses the asterisks
		return nil, nil
	}
	// The decoder skips line breaks, which the length does not.
	if b, err := base64.StdEncoding.Strict().DecodeString(key); err != nil || len(b) != KeyLen || len(key) != base64.StdEncoding.EncodedLen(KeyLen) {
		return nil, []error{fmt.Errorf("%s is not a WireGuard key: want %d bytes in base64 (%d characters), as wg genkey writes them, "+
			"or auto, none or an empty value", k, KeyLen, base64.StdEncoding.EncodedLen(KeyLen))}
	}
	return nil, nil
}

// wireguardPeerKeys are the attributes with a key that RouterOS generates for auto.
var wireguardPeerKeys = map[string]string{"private_key": "private-key", "preshared_key": "preshared-key"}

// wireguardKeyKept is for a key of a peer: auto takes the key that is there, so
// RouterOS generates one once, and none is the same as no key. The asterisks in
// the state are a key nobody has seen (keepUnseen): the plan shows that auto
// takes it, and nothing is written.
func wireguardKeyKept(_, old, new string, _ *schema.ResourceData) bool {
	return old == new || new == wireguardKeyAuto && !noWireguardKey(old) && !isHidden(old) || noWireguardKey(old) && noWireguardKey(new)
}

// peerKeyValue is the value that the configuration has for a key of a peer.
func peerKeyValue(attribute string, config cty.Value) string {
	if attribute == "private_key" {
		return trimmedKey(config.AsString())
	}
	return config.AsString()
}

// wireguardKeyMade tells whether RouterOS makes the key of the attribute, or
// clears it, in the apply of this plan: wireguardPeerKeysDiff planned it as
// not known.
func wireguardKeyMade(d *schema.ResourceData, attribute string) bool {
	plan := d.GetRawPlan()
	return !plan.IsKnown() || !plan.IsNull() && !plan.GetAttr(attribute).IsKnown()
}

// writeWireguardPeerKeys changes what is sent of the keys of a peer. A key of
// the configuration goes as it is. The words are sent only when the plan has a
// change for them: the value of the state is a key that may have been changed
// on the router since.
func writeWireguardPeerKeys(item MikrotikItem, d *schema.ResourceData) {
	config := d.GetRawConfig()
	private := false // a private key is sent that the router does not have
	for attribute, field := range wireguardPeerKeys {
		if !attributeConfigured(d, attribute) {
			// Left out, it stays, or RouterOS changes it. d.Get has an empty value for a private key that
			// wireguardPeerKeysDiff planned as not known, because of its StateFunc.
			delete(item, field)
			continue
		}
		v := peerKeyValue(attribute, config.GetAttr(attribute))
		if v != wireguardKeyAuto && !noWireguardKey(v) {
			private = private || attribute == "private_key" && d.HasChange(attribute)
			continue
		}
		if !wireguardKeyMade(d, attribute) {
			delete(item, field)
			continue
		}
		private = private || attribute == "private_key"
		item[field] = wireguardKeyAuto
		if v != wireguardKeyAuto {
			// What the word none does depends on the version (TestAccWireguardPeerKeyWrites): 7.24.8 keeps
			// the private key, 7.25.3 calculates the public key of zeros and refuses none for a preshared key, and
			// 7.26rc4 refuses it for both.
			item[field] = ""
		}
	}
	// RouterOS drops the private key when it gets a public one alone, also the one it has.
	update := d.Id() != "" && !d.IsNewResource()
	if update && !private && !d.HasChange("public_key") || !attributeConfigured(d, "public_key") {
		delete(item, "public-key")
	}
}

// wireguardPeerKeysDiff plans what the apply makes as not known yet: the key
// that RouterOS generates for auto, the empty one for none, and the public key
// that it calculates from the private one. Another resource that refers to
// them would otherwise fail in the apply.
//
// The private key wins over a public key in the same write, so one next to a key
// that RouterOS generates never takes effect. Next to a key that is generated
// already it is refused, too: written alone it drops that key, which the plan
// would not show.
func wireguardPeerKeysDiff(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	config := d.GetRawConfig()
	if !config.IsKnown() || config.IsNull() {
		return nil
	}
	privateChanges, generated := false, false
	for attribute := range wireguardPeerKeys {
		v := config.GetAttr(attribute)
		if v.IsKnown() && v.IsNull() {
			continue
		}
		before, _ := d.GetChange(attribute)
		old := before.(string)
		if attribute == "private_key" {
			old = trimmedKey(old)
		}
		if v.IsKnown() && old == writeOnlyPlaceholder && peerKeyValue(attribute, v) == wireguardKeyAuto {
			return fmt.Errorf("%[1]s = \"auto\" keeps the key that the peer has, and that one came from %[1]s_wo, so Terraform does not "+
				"know it. Set %[1]s to a key. Or apply %[1]s = \"none\" first, which removes the key, and \"auto\" after that. %[2]s",
				attribute, destroyRefused)
		}
		changes, made := true, false
		if v.IsKnown() {
			value := peerKeyValue(attribute, v)
			auto, none := value == wireguardKeyAuto, noWireguardKey(value)
			made = auto && noWireguardKey(old) || none && !noWireguardKey(old)
			changes = made || !auto && !none && value != old && (attribute != "private_key" || !SameX25519Key(value, old))
			generated = generated || attribute == "private_key" && auto && made
		}
		if made {
			if err := d.SetNewComputed(attribute); err != nil {
				return err
			}
		}
		if attribute == "private_key" {
			// Without a private key the public one stays.
			privateChanges = changes && (!v.IsKnown() || !noWireguardKey(peerKeyValue(attribute, v)))
		}
	}
	private, public := config.GetAttr("private_key"), config.GetAttr("public_key")
	oldPrivate, _ := d.GetChange("private_key")
	oldPublic, _ := d.GetChange("public_key")
	samePublic := public.IsKnown() && (public.IsNull() || trimmedKey(public.AsString()) == oldPublic)
	if private.IsKnown() && private.IsNull() && !samePublic && !noWireguardKey(oldPrivate.(string)) {
		// RouterOS drops the private key (writeWireguardPeerKeys).
		return d.SetNewComputed("private_key")
	}
	if private.IsKnown() && !samePublic && public.IsKnown() && private.RawEquals(cty.StringVal(writeOnlyPlaceholder)) {
		return errors.New("another public_key, and the same private_key_wo_version: RouterOS drops the private key when it gets a public " +
			"one alone, and the provider does not know the private key. If the private key is another one now, change " +
			"private_key_wo_version, too. If it is not, remove public_key: RouterOS calculates it. " + destroyRefused)
	}
	if public.IsNull() {
		if d.Id() != "" && privateChanges {
			return d.SetNewComputed("public_key")
		}
		return nil
	}
	if !private.IsKnown() || private.IsNull() || peerKeyValue("private_key", private) != wireguardKeyAuto || !public.IsKnown() {
		return nil
	}
	if !generated && samePublic {
		return nil
	}
	return errors.New("public_key does not belong to the key that private_key = \"auto\" generates: remove public_key, and read " +
		"it from this resource. For a peer that has its own private key, remove private_key, or set it to \"none\". " + destroyRefused)
}

// nameHiddenKeys has the state say auto for a key that RouterOS generated and
// hides from this login, and nothing for one that is removed. Every other key
// is the one of the plan (keepHidden). It warns about what Terraform does not
// know.
func nameHiddenKeys(change crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := change(ctx, d, m)
		if diags.HasError() || d.Id() == "" {
			return diags
		}
		for _, attribute := range slices.Sorted(maps.Keys(wireguardPeerKeys)) {
			if !isHidden(d.Get(attribute)) {
				continue
			}
			auto := attributeConfigured(d, attribute) && peerKeyValue(attribute, d.GetRawConfig().GetAttr(attribute)) == wireguardKeyAuto
			warning := diag.Diagnostic{Severity: diag.Warning, AttributePath: cty.GetAttrPath(attribute)}
			if !wireguardKeyMade(d, attribute) {
				if state := d.GetRawState(); auto && !state.IsNull() && !state.GetAttr(attribute).IsNull() &&
					isHidden(state.GetAttr(attribute).AsString()) {
					warning.Summary = "RouterOS hides from this login whether the peer has a " + attribute
					warning.Detail = "The provider wrote none, so a key that is on the router stays. If the peer has no key yet, " +
						"replace it with terraform apply -replace, or give the login the policy sensitive."
					diags = append(diags, warning)
				}
				continue
			}
			value := "" // RouterOS hides an empty key, too
			if auto {
				value = wireguardKeyAuto
				warning.Summary = "RouterOS generated " + attribute + " and hides it from this login"
				warning.Detail = "The state has the word auto in its place, and so has every resource that refers to it: another peer " +
					"with this value gets a key of its own. To use the key elsewhere, give the login the policy sensitive, or set a key."
				diags = append(diags, warning)
			}
			if err := d.Set(attribute, value); err != nil {
				return append(diags, diag.FromErr(err)...)
			}
		}
		return diags
	}
}

const wireguardKeyWords = "Left out, the peer keeps the key it has on the router. `none` and `\"\"` remove it. With `auto` " +
	"RouterOS generates a key once: it stays, and is in the state as a secret. For a new one use `terraform apply -replace`, or " +
	"set a key. RouterOS hides the key from a login without the policy `sensitive`. The state then has the word `auto` for a key " +
	"that RouterOS generated, or the key itself if the state had it before. A resource that refers to the attribute gets the " +
	"same: another peer that gets the word `auto` has a key of its own generated. To use the key elsewhere, give the login the " +
	"policy, or set a key. Such a login does not see a key that was set outside Terraform either, and `none` does not remove " +
	"that one: use `terraform apply -replace`. After an import, or with the state of a release up to 2.13.0, it cannot tell " +
	"whether the peer has a key: with `auto` the provider takes it for one, writes nothing and warns."

const trimmedKeyWords = " White space around the key is dropped, such as the end of the line that `file()` reads."

// ResourceInterfaceWireguardPeer https://help.mikrotik.com/docs/display/ROS/WireGuard#WireGuard-Peers
func ResourceInterfaceWireguardPeer() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath(wireguardPeersPath),
		MetaId:           PropId(Id),

		"allowed_address": {
			Type:     schema.TypeList,
			Required: true,
			Description: "List of IP (v4 or v6) addresses with CIDR masks from which incoming traffic for this peer " +
				"is allowed and to which outgoing traffic for this peer is directed. The catch-all 0.0.0.0/0 may be " +
				"specified for matching all IPv4 addresses, and ::/0 may be specified for matching all IPv6 addresses.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
				// ValidateFunc: ValidationIpAddress,
			},
		},
		"client_address": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     ListElem(),
			Description: "Addresses of the WireGuard interface of the client that is set up from the generated " +
				"configuration (for example a phone that scans the QR code), in order.",
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual),
		},
		"client_allowed_address": {
			Type:     schema.TypeSet,
			Optional: true,
			Elem:     ListElem(),
			Description: "IP (v4 or v6) prefixes that the client, when it is set up from the generated " +
				"configuration (for example a QR code), sends through the tunnel (`AllowedIPs` of the client).",
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual),
		},
		"client_dns": {
			Type:     schema.TypeList,
			Optional: true,
			Elem:     ListElem(),
			Description: "DNS servers of the client that is set up from the generated configuration, in order of " +
				"use. Specify when using WireGuard Server as a VPN gateway for peer traffic.",
			DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual),
		},
		"client_endpoint": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "The IP address and port number of the WireGuard Server.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"client_keepalive": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Same as persistent-keepalive but from peer side.",
			ValidateFunc:     ValidationTime,
			DiffSuppressFunc: TimeEqual,
		},
		"client_listen_port": {
			Type:     schema.TypeInt,
			Optional: true,
			Description: "The local port upon which this WireGuard tunnel will listen for incoming traffic from peers, " +
				"and the port from which it will source outgoing packets. Left out, a port other than `0` stays " +
				"on the router; to remove it, leave it out here and run `/interface/wireguard/peers/unset [find name=peer1] " +
				"value-name=client-listen-port` on the router (RouterOS 7.25+; 7.24 keeps the port, only a new peer is " +
				"without one). With `0`, the generated configuration has the port 51820.",
			ValidateFunc:     Validation64k,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"client_mtu": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "MTU set on the client when it imports the configuration. RouterOS 7.25+.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"current_endpoint_address": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The most recent source IP address of correctly authenticated packets from the peer.",
		},
		"current_endpoint_port": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "The most recent source IP port of correctly authenticated packets from the peer.",
		},
		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		"endpoint_address": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "An endpoint IP or hostname can be left blank to allow remote connection from any address.",
		},
		"endpoint_port": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			Description:  "An endpoint port can be left blank to allow remote connection from any port.",
			ValidateFunc: ValidationNumber(0, maxUint32),
		},
		KeyInterface: PropInterfaceRw,
		"is_responder": {
			Type:     schema.TypeBool,
			Optional: true,
			Description: "Specifies if peer is intended to be connection initiator or only responder. Should be used on " +
				"WireGuard devices that are used as `servers` for other devices as clients to connect to. Otherwise " +
				"router will all repeatedly try to connect `endpoint-address` or `current-endpoint-address` causing " +
				"unnecessary system logs to be written.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"last_handshake": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Time in seconds after the last successful handshake.",
		},
		KeyName: PropNameOptional("Name of the tunnel."),
		"persistent_keepalive": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "A seconds interval, between 1 and 65535 inclusive (`0s` for none), of how often to send an authenticated " +
				"empty packet to the peer for the purpose of keeping a stateful firewall or NAT mapping valid " +
				"persistently. For example, if the interface very rarely sends traffic, but it might at anytime " +
				"receive traffic from a peer, and it is behind NAT, the interface might benefit from having a " +
				"persistent keepalive interval of 25 seconds.",
			DiffSuppressFunc: TimeEqual,
			ValidateFunc:     ValidationDurationBetween(0, 65535),
		},
		"preshared_key": {
			Type:      schema.TypeString,
			Optional:  true,
			Computed:  true,
			Sensitive: true,
			Description: "A **base64** preshared key. Optional, and may be omitted. This option adds an additional layer " +
				"of symmetric-key cryptography to be mixed into the already existing public-key cryptography, for " +
				"post-quantum resistance. " + wireguardKeyWords,
			DiffSuppressFunc: wireguardKeyKept,
		},
		"private_key": {
			Type:      schema.TypeString,
			Optional:  true,
			Computed:  true,
			Sensitive: true,
			Description: "The base64 private key of the peer itself, for the configuration that RouterOS generates for " +
				"it (for example a QR code). The plan refuses a value that is not a key of 32 bytes in base64, `auto`, `none` or `\"\"`. " +
				"RouterOS shows a key whose bits are not set as WireGuard sets them (`wg genkey` does) with those bits set: it is " +
				"the same key, and no change. " + wireguardKeyWords + trimmedKeyWords,
			StateFunc:    trimmedKey,
			ValidateFunc: validatePeerPrivateKey,
			DiffSuppressFunc: func(k, old, new string, d *schema.ResourceData) bool {
				return wireguardKeyKept(k, trimmedKey(old), new, d) || SameX25519Key(trimmedKey(old), new)
			},
		},
		"public_key": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true,
			Description: "The public key of the peer. Left out, RouterOS calculates it from `private_key`, and one of the " +
				"two is required. `private_key` wins: a `public_key` that does not belong to it " +
				"shows a change in every plan, and next to `private_key = \"auto\"` the plan refuses it. A change of it removes " +
				"a private key that the configuration leaves out. The plan does not show this with a login without the policy " +
				"`sensitive`, if the key was set outside Terraform." + trimmedKeyWords,
			StateFunc:    trimmedKey,
			ValidateFunc: validateTrimmedKey,
			AtLeastOneOf: []string{"private_key", "public_key"},
		},
		"rx": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The total amount of bytes received from the peer.",
		},
		"tx": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The total amount of bytes transmitted to the peer.",
		},
	}
	return upgradeStringsToLists(&schema.Resource{
		CreateContext: nameHiddenKeys(DefaultCreate(resSchema)),
		ReadContext:   DefaultRead(resSchema),
		// The answer to an update over the API does not have the keys that RouterOS makes.
		UpdateContext: nameHiddenKeys(thenRead(DefaultUpdate(resSchema), DefaultRead(resSchema))),
		DeleteContext: DefaultDelete(resSchema),
		CustomizeDiff: wireguardPeerKeysDiff,
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}, "client_address", "client_allowed_address", "client_dns")
}
