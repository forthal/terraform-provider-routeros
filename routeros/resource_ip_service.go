package routeros

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

/*
  {
    ".id": "*0",
    "address": "",
    "disabled": "false",
    "invalid": "false",
    "name": "telnet",
    "port": "23",
    "vrf": "main"
  },
  {
    ".id": "*6",
    "address": "",
    "certificate": "https-cert",
    "disabled": "false",
    "invalid": "false",
    "name": "www-ssl",
    "port": "443",
    "tls-version": "any",
    "vrf": "main"
  },
*/

// https://help.mikrotik.com/docs/display/ROS/Services
func ResourceIpService() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/ip/service"),
		MetaId:           PropId(Name),

		"address": {
			Type:     schema.TypeString,
			Optional: true,
			Default:  "",
			Description: "Comma-separated list of IP/IPv6 prefixes from which the service is accessible. Empty " +
				"means any address. RouterOS 7.24 and newer call this property `available-from`; the provider " +
				"maps `address` to it. **Warning:** when `address` is not set, the provider sends an empty value " +
				"and removes any restriction set on the router, so the service accepts connections from any " +
				"address. Set `address` explicitly, also after an import.",
			DiffSuppressFunc: PrefixListEqual,
		},
		"certificate": {
			Type:     schema.TypeString,
			Optional: true,
			Description: "The name of the certificate used by a particular service. Applicable only for services " +
				"that depend on certificates ( www-ssl, api-ssl ).",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyDisabled: PropDisabledRw,
		KeyDynamic:  PropDynamicRo,
		KeyInvalid:  PropInvalidRo,
		"max_sessions": {
			Type:             schema.TypeInt,
			Optional:         true,
			Description:      "Maximum number of concurrent connections to a particular service. This option is available in RouterOS starting from version 7.16.",
			ValidateFunc:     validation.IntAtLeast(1),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"name": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Service name.",
		},
		"numbers": {
			Type:     schema.TypeString,
			Required: true,
			Description: "The name of the service whose settings will be changed ( api, api-ssl, ftp, ssh, telnet, " +
				"winbox, www, www-ssl ).",
			// Changing the service replaces the resource: Delete only removes it from the state.
			ForceNew: true,
			ValidateFunc: validation.StringInSlice([]string{"api", "api-ssl", "ftp", "ssh", "telnet", "winbox",
				"www", "www-ssl"}, false),
		},
		"port": {
			Type:         schema.TypeInt,
			Required:     true,
			Description:  "The port particular service listens on.",
			ValidateFunc: validation.IntBetween(1, 65535),
		},
		"proto": {
			Type:     schema.TypeString,
			Computed: true,
		},
		"tls_version": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Specifies which TLS versions to allow by a particular service.",
			ValidateFunc:     validation.StringInSlice([]string{"any", "only-1.2"}, false),
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		KeyVrf: PropVrfRw,
	}

	resCreateUpdate := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, metadata := TerraformResourceDataToMikrotik(resSchema, d)

		d.SetId(d.Get("numbers").(string))

		var resUrl string
		if m.(Client).GetTransport() == TransportREST {
			// https://router/rest/system/identity/set
			// https://router/rest/caps-man/manager/set
			resUrl = "/set"
		}

		err := m.(Client).SendRequest(crudPost, &URL{Path: metadata.Path + resUrl}, item, nil)
		if err != nil {
			return diag.FromErr(err)
		}

		return resourceIpServiceRead(resSchema, d, m.(Client))
	}

	return &schema.Resource{
		CreateContext: resCreateUpdate,
		ReadContext: func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
			return resourceIpServiceRead(resSchema, d, m.(Client))
		},
		UpdateContext: resCreateUpdate,
		DeleteContext: DefaultSystemDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: importIpServiceState,
		},

		Schema: resSchema,
	}
}

// Since RouterOS 7.20, /ip/service also lists a dynamic row for every open
// connection to a service (for example one per SSH session), with the same
// name as the service. Every lookup therefore asks for the static row only
// (dynamic=false). The resource ID stays the service name.

// findIpService returns the static /ip/service row whose field equals value.
// It returns nil when there is none.
// field is a Terraform attribute name or a RouterOS property name; an
// attribute that RouterOS renamed (address -> available-from on 7.24+) is
// mapped to the name the router uses.
func findIpService(field, value string, c Client) (MikrotikItem, error) {
	if mt, ok := AttributeDrift(RouterOSVersion, "/ip/service")[strings.ReplaceAll(field, "-", "_")]; ok {
		field = mt
	}
	if c.GetTransport() == TransportREST {
		// The REST client joins the query as written: escape '&', '+', spaces and the like.
		value = strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
	}
	res, err := ReadItemsFiltered([]string{SnakeToKebab(field) + "=" + value, "dynamic=false"}, "/ip/service", c)
	if err != nil {
		return nil, err
	}
	switch len(*res) {
	case 0:
		return nil, nil
	case 1:
		return (*res)[0], nil
	default:
		return nil, fmt.Errorf("more than one service found: %v=%v", field, value)
	}
}

func resourceIpServiceRead(s map[string]*schema.Schema, d *schema.ResourceData, c Client) diag.Diagnostics {
	item, err := findIpService("name", d.Id(), c)
	if err != nil {
		return diag.FromErr(err)
	}
	if item == nil {
		d.SetId("")
		return nil
	}

	diags := MikrotikResourceDataToTerraform(item, s, d)
	// "numbers" is not a field of the router; after an import it would stay empty.
	if err := d.Set("numbers", item["name"]); err != nil {
		diags = append(diags, diag.FromErr(err)...)
	}
	return diags
}

// importIpServiceState takes a service name ("ssh"), its ID ("*4") or a
// field=value pair, and sets the resource ID to the service name.
func importIpServiceState(ctx context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	field, value := "name", d.Id()
	switch {
	case value == "":
		return nil, fmt.Errorf("empty import ID")
	case value[0] == '*':
		field = ".id"
	default:
		if f, v, ok := strings.Cut(value, "="); ok {
			field, value = f, v
		}
	}

	item, err := findIpService(field, value, m.(Client))
	if err != nil {
		return nil, err
	}
	if item == nil || item["name"] == "" {
		return nil, fmt.Errorf("service not found: %v=%v", field, value)
	}
	d.SetId(item["name"])

	return []*schema.ResourceData{d}, nil
}

// PrefixListEqual is a DiffSuppressFunc for comma-separated lists of IPv4 and
// IPv6 prefixes. The lists are compared as sets: a host may be written with or
// without its full prefix length (192.0.2.1 equals 192.0.2.1/32, 2001:db8::1
// equals 2001:db8::1/128). Host bits are kept: 192.0.2.1/24 differs from
// 192.0.2.0/24, so a mistyped prefix shows as a change (and RouterOS rejects
// it). Elements that are not addresses are compared as written.
func PrefixListEqual(k, oldValue, newValue string, d *schema.ResourceData) bool {
	normalize := func(s string) []string {
		var res []string
		for _, e := range strings.Split(s, ",") {
			e = strings.TrimSpace(e)
			if e == "" {
				continue
			}
			if p, err := netip.ParsePrefix(e); err == nil {
				e = p.String()
			} else if a, err := netip.ParseAddr(e); err == nil {
				e = netip.PrefixFrom(a, a.BitLen()).String()
			}
			res = append(res, e)
		}
		slices.Sort(res)
		return slices.Compact(res)
	}

	return slices.Equal(normalize(oldValue), normalize(newValue))
}
