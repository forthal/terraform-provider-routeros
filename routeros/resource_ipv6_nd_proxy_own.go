package routeros

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const (
	// ndProxyRefused is in the error of RouterOS for the removal of a proxy whose interface is
	// gone (7.24.8, 7.25.3 and 7.26rc4).
	ndProxyRefused = "could not get interface index"
	// ndProxyOther is the loopback interface, which RouterOS makes, and no user. No
	// other host is on it, so a proxy there answers for nobody.
	ndProxyOther = "lo"
)

// reItemNumber is what RouterOS shows for an item that is gone: *429.
var reItemNumber = regexp.MustCompile(`^\*[0-9A-F]+$`)

// deleteNdProxy removes a proxy as any other item. Only if RouterOS refuses that because the
// interface of the proxy is gone, it gives the proxy another one, turned off in the same write,
// and removes it then. With safe_mode each of the two writes has its own check.
func deleteNdProxy(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		refused := ResourceDelete(ctx, s, d, m)
		if !slices.ContainsFunc(refused, func(e diag.Diagnostic) bool { return strings.Contains(e.Summary, ndProxyRefused) }) {
			return refused
		}
		metadata, c := GetMetadata(s), m.(Client)
		items, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, c)
		if err != nil || len(*items) != 1 || !reItemNumber.MatchString((*items)[0][KeyInterface]) {
			return refused
		}
		proxy := (*items)[0]
		id, gone := proxy.GetID(Id), proxy[KeyInterface]
		other := MikrotikItem{KeyInterface: ndProxyOther, KeyDisabled: BoolToMikrotikJSON(true)}
		if _, err := UpdateItem(&ItemId{Id, id}, metadata.Path, other, c); err != nil {
			return diag.FromErr(fmt.Errorf("RouterOS does not remove the proxy for %s, as its interface is gone (it shows %s), "+
				"and did not take the interface %s for it: %w. On the router, give it an interface that exists, and destroy it "+
				"again: %s/set %s interface=... disabled=yes", proxy["address"], gone, ndProxyOther, err, metadata.Path, id))
		}
		diags := ResourceDelete(ctx, s, d, m)
		if diags.HasError() {
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Error,
				Summary:  fmt.Sprintf("The proxy for %s is still on the router, turned off", proxy["address"]),
				Detail: fmt.Sprintf("Its interface was gone (%s), so it has the interface %s now. Destroy it again, or remove it on "+
					"the router: %s/remove %s. If you keep it, it stays turned off until the configuration has disabled = false.",
					gone, ndProxyOther, metadata.Path, id),
			})
		}
		return diags
	}
}
