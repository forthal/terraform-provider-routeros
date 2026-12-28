package routeros

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// menuOfResource is the menu of a resource by its name. The path that a resource has decides, as its name does not tell a
// hyphen from a slash: routeros_routing_filter_select_rule is /routing/filter/select-rule. Any other name is taken for
// the path itself. A resource without a menu of its own has nothing to put in an order.
func menuOfResource(name string, resource func(string) *schema.Resource) (string, error) {
	r := resource(name)
	if r == nil || r.Schema[MetaResourcePath] == nil {
		return "/" + strings.ReplaceAll(strings.TrimPrefix(name, "routeros_"), "_", "/"), nil
	}
	path, _ := r.Schema[MetaResourcePath].Default.(string)
	if !strings.HasPrefix(path, "/") || name == "routeros_move_items" {
		return "", fmt.Errorf("the resource %s has no menu with items that can be put in an order: resource_name takes "+
			"one that has, such as routeros_ip_firewall_filter", name)
	}
	return path, nil
}

// ResourceMoveItems puts items in an order. resource finds a resource of the provider by its name.
func ResourceMoveItems(resource func(string) *schema.Resource) *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/path"),
		MetaId:           PropId(Id),

		"resource_name": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "Resource name in the notation ```routeros_ip_firewall_filter```.",
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^routeros(_\w+)+$`), ""),
			AtLeastOneOf: []string{"resource_name", "resource_path"},
		},
		"resource_path": {
			Type:         schema.TypeString,
			Optional:     true,
			Description:  "URL path of the resource in the notation ```/ip/firewall/filter```.",
			ValidateFunc: validation.StringMatch(regexp.MustCompile(`^(/\w+(-\w+)*)+$`), ""),
			AtLeastOneOf: []string{"resource_name", "resource_path"},
		},
		"sequence": {
			Type:     schema.TypeList,
			Required: true,
			Description: "List identifiers in the required sequence. To locate the ```sequence``` before an " +
				"existing rule, add its ```id``` to the last element of the ```sequence```. With fewer than two " +
				"elements there is nothing to move.",
			Elem: &schema.Schema{
				Type: schema.TypeString,
			},
		},
		// "anchor_rule": {
		// 	Type:     schema.TypeString,
		// 	Optional: true,
		// 	Description: "The rule before which the ```sequence``` of rules will be placed. If this field is not specified, " +
		// 		"the rules will be placed before the last element of the ```sequence```.",
		// },
	}
	// resPath is the menu path of the rules: resource_path, or that of resource_name. The API needs
	// the leading slash ("/ip/firewall/mangle/move"); without it the router answers "no such command prefix".
	resPath := func(d interface {
		Get(string) any
		GetOk(string) (any, bool)
	}) (string, error) {
		if path, ok := d.GetOk("resource_path"); ok {
			return path.(string), nil
		}
		return menuOfResource(d.Get("resource_name").(string), resource)
	}

	resRead := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		path, err := resPath(d)
		if err != nil {
			return diag.FromErr(err)
		}
		res, err := ReadItems(nil, path, m.(Client))
		if err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgGet, err))
			return diag.FromErr(fmt.Errorf("reading the items of the menu %s: %w", path, err))
		}

		// An empty table is not a missing resource: the sequence is then empty, which is a diff only if the
		// configuration lists rules.
		var conf = make(map[string]struct{})
		for _, v := range d.Get("sequence").([]any) {
			conf[v.(string)] = struct{}{}
		}

		// TODO It is necessary to sometime transfer the logic for monotonous reading of the sequence, so that it is possible
		// to control the correctness of the position of the rules and possibly introduce an anchor rule.
		// This check will not work in all cases!!!
		var list []string
		for _, r := range *res {
			if id, ok := r[".id"]; ok {
				if _, ok := conf[id]; ok {
					list = append(list, id)
				}
			}
		}

		d.Set("sequence", list)
		return nil
	}

	resCreateUpdate := func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		var list []string
		for _, v := range d.Get("sequence").([]any) {
			list = append(list, v.(string))
		}

		path, err := resPath(d)
		if err != nil {
			return diag.FromErr(err)
		}
		id := strings.ReplaceAll(strings.TrimLeft(path, "/"), "/", ".")

		// The last element is the destination, the others are moved before it. A sequence built from a list of
		// rules that can be empty or hold one rule (upstream issue #854) leaves nothing to move. RouterOS takes a
		// move of nothing as a no-op, so this is a warning rather than an error that would break such configs.
		if len(list) < 2 {
			d.SetId(id)
			diags := resRead(ctx, d, m)
			return append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "Nothing to move",
				Detail: fmt.Sprintf("The sequence has %d element(s); at least two are needed to move rules "+
					"(the last one is the destination).", len(list)),
				AttributePath: cty.GetAttrPath("sequence"),
			})
		}

		// if anchor, ok := d.GetOk("anchor_rule"); ok {
		// 	item = MikrotikItem{
		// 		"numbers":     strings.Join(list, ","),
		// 		"destination": anchor.(string),
		// 	}
		// } else {
		var item MikrotikItem = MikrotikItem{
			"numbers":     strings.Join(list[:len(list)-1], ","),
			"destination": list[len(list)-1],
		}
		// }

		url := &URL{Path: path}
		if m.(Client).GetTransport() == TransportREST {
			url.Path += "/move"
		}
		if err := m.(Client).SendRequest(crudMove, url, item, nil); err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPut, err))
			return diag.FromErr(fmt.Errorf("moving items in the menu %s: %w", path, err))
		}

		d.SetId(id)

		return resRead(ctx, d, m)
	}

	return &schema.Resource{
		CreateContext: resCreateUpdate,
		ReadContext:   resRead,
		UpdateContext: resCreateUpdate,
		DeleteContext: DefaultSystemDelete(resSchema),
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ any) error {
			if !d.NewValueKnown("resource_name") || !d.NewValueKnown("resource_path") {
				return nil
			}
			_, err := resPath(d)
			return err
		},

		Schema: resSchema,
	}
}
