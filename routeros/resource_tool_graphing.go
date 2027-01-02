package routeros

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/*
[
  {
    ".id": "*0",
    "disabled": "false",
    "interface": "all",
    "allow-address": "0.0.0.0/0",
    "store-on-disk": "true"
  },
  {...}
*/

// https://help.mikrotik.com/docs/spaces/ROS/pages/22773810/Graphing#Graphing-Interfacegraphing
func ResourceToolGraphingInterface() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/tool/graphing/interface"),
		MetaId:           PropId(Id),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		KeyInterface: {
			Type:        schema.TypeString,
			Required:    true,
			ForceNew:    true, // RouterOS: Can't change interface, please create new config
			Description: "Name of the interface.",
		},
		"allow_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Network that can see the graphs, IPv4 or IPv6, such as `192.0.2.0/24`. All networks can when it is `0.0.0.0/0`.",
			ValidateFunc:     validateGraphingAddress,
			DiffSuppressFunc: NotUserProvidedOr(singleHostEqual),
		},
		"store_on_disk": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Defines whether to store collected information on system drive.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: ImportStateCustomContext(resSchema),
		},

		Schema: resSchema,
	}
}

/*
[
  {
    ".id": "*0",
    "disabled": "false",
    "simple-queue": "all",
    "allow-address": "0.0.0.0/0",
    "allow-target": "true",
    "store-on-disk": "true"
  },
  {...}
*/

// https://help.mikrotik.com/docs/spaces/ROS/pages/22773810/Graphing#Graphing-Queuegraphing
func ResourceToolGraphingQueue() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/tool/graphing/queue"),
		MetaId:           PropId(Id),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		"simple_queue": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			ForceNew:    true, // RouterOS: Can't change queue, please create new config
			Description: "Defines which queues will be monitored. all means that all queues on router will be monitored, as when it is left out.",
		},
		"allow_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Network that can see the graphs, IPv4 or IPv6, such as `192.0.2.0/24`. All networks can when it is `0.0.0.0/0`.",
			ValidateFunc:     validateGraphingAddress,
			DiffSuppressFunc: NotUserProvidedOr(singleHostEqual),
		},
		"allow_target": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Whether to allow access to graphs from queue's target-address.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"store_on_disk": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Defines whether to store collected information on system drive.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	return &schema.Resource{
		CreateContext: createWithoutEmpty(resSchema, "simple_queue"),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}
}

/*
[
  {
    ".id": "*0",
    "disabled": "false",
    "allow-address": "0.0.0.0/0",
    "store-on-disk": "true"
  },
  {...}
*/

// https://help.mikrotik.com/docs/spaces/ROS/pages/22773810/Graphing#Graphing-Resourcegraphing
func ResourceToolGraphingResource() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/tool/graphing/resource"),
		MetaId:           PropId(Id),

		KeyComment:  PropCommentRw,
		KeyDisabled: PropDisabledRw,
		"allow_address": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Network that can see the graphs, IPv4 or IPv6, such as `192.0.2.0/24`. All networks can when it is `0.0.0.0/0`.",
			ValidateFunc:     validateGraphingAddress,
			DiffSuppressFunc: NotUserProvidedOr(singleHostEqual),
		},
		"store_on_disk": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      "Defines whether to store collected information on system drive.",
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	return &schema.Resource{
		CreateContext: DefaultCreate(resSchema),
		ReadContext:   DefaultRead(resSchema),
		UpdateContext: DefaultUpdate(resSchema),
		DeleteContext: DefaultDelete(resSchema),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema: resSchema,
	}
}

// validateGraphingAddress is for the networks that can see the graphs. The empty text passes, as a module may give it for
// "not set".
func validateGraphingAddress(i interface{}, k string) ([]string, []error) {
	if i == "" {
		return nil, nil
	}
	return validateNetwork(i, k)
}
