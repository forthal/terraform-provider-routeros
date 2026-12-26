package routeros

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// deleteNdProxy removes a proxy also when its interface is gone. RouterOS then shows the number
// of the interface, *429, and refuses the removal: "could not get interface index for device"
// (7.24.8, 7.25.3 and 7.26rc4). With an interface that every router has, it removes it. The
// proxy is turned off in the same write, so that it answers for nobody there.
func deleteNdProxy(s map[string]*schema.Schema) schema.DeleteContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		metadata, c := GetMetadata(s), m.(Client)
		res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, c)
		if err != nil && !errors.Is(err, errorNoLongerExists) {
			return diag.FromErr(err)
		}
		if err == nil && len(*res) > 0 && strings.HasPrefix((*res)[0]["interface"], "*") {
			other := MikrotikItem{"interface": "lo", KeyDisabled: BoolToMikrotikJSON(true)}
			if _, err := UpdateItem(&ItemId{Id, (*res)[0].GetID(Id)}, metadata.Path, other, c); err != nil {
				return diag.FromErr(fmt.Errorf("the interface of the proxy is gone, and it cannot have another one before its removal: %w", err))
			}
		}
		return ResourceDelete(ctx, s, d, m)
	}
}
