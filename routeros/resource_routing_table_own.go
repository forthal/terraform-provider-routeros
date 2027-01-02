package routeros

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// routingTableItem sends the flag fib as RouterOS takes it: without a value, or not at all.
func routingTableItem(resSchema map[string]*schema.Schema, d *schema.ResourceData) (MikrotikItem, *MikrotikItemMetadata) {
	item, metadata := TerraformResourceDataToMikrotik(resSchema, d)
	if b, ok := item["fib"]; ok {
		if b == "no" {
			delete(item, "fib")
		} else {
			item["fib"] = ""
		}
	}
	return item, metadata
}

func routingTableCreate(resSchema map[string]*schema.Schema) schema.CreateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, metadata := routingTableItem(resSchema, d)

		res, err := CreateItem(ctx, item, metadata.Path, m.(Client))
		if err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPut, err))
			return diag.FromErr(err)
		}

		// The answer has no id if it was cut off, and the table is on the router all the same.
		if res, err = createdItem(res, item, metadata.Path, m.(Client)); err != nil {
			return diag.FromErr(err)
		}

		// ... If no ID is set, Terraform assumes the resource was not created successfully;
		// as a result, no state will be saved for that resource.
		if res.GetID(Id) == "" {
			return diag.Diagnostics{
				diag.Diagnostic{
					Severity: diag.Error,
					Summary:  "The resource ID was not found in the response",
				},
			}
		}

		// Response ID.
		d.SetId(res.GetID(Id))

		return routingTableRead(resSchema)(ctx, d, m)
	}
}

func routingTableRead(resSchema map[string]*schema.Schema) schema.ReadContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		metadata := GetMetadata(resSchema)

		res, err := ReadItems(&ItemId{metadata.IdType, d.Id()}, metadata.Path, m.(Client))
		if err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgGet, err))
			return diag.FromErr(err)
		}

		// Resource not found.
		if len(*res) == 0 {
			d.SetId("")
			return nil
		}

		r := (*res)[0]

		d.SetId(r.GetID(metadata.IdType))

		// RouterOS reports the flag without a value, and only when it is set.
		if _, ok := r["fib"]; ok {
			r["fib"] = "yes"
		} else {
			r["fib"] = "no"
		}

		return MikrotikResourceDataToTerraform(r, resSchema, d)
	}
}

func routingTableUpdate(resSchema map[string]*schema.Schema) schema.UpdateContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, metadata := routingTableItem(resSchema, d)

		id, err := dynamicIdLookup(metadata.IdType, metadata.Path, m.(Client), d)
		if err != nil {
			// There is nothing to update, because resource id not found
			// or some other error.
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPatch, err))
			return diag.FromErr(err)
		}

		if _, err := UpdateItem(&ItemId{Id, id}, metadata.Path, item, m.(Client)); err != nil {
			ColorizedDebug(ctx, fmt.Sprintf(ErrorMsgPatch, err))
			return diag.FromErr(err)
		}

		return routingTableRead(resSchema)(ctx, d, m)
	}
}
