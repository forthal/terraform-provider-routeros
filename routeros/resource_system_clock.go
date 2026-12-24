package routeros

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

/* {
  "date": "2024-05-17",
  "dst-active": "false",
  "gmt-offset": "+01:00",
  "time": "17:58:11",
  "time-zone-autodetect": "false",
  "time-zone-name": "Etc/GMT-1"
} */

// systemClockRunning are the attributes that change on the router by themselves.
//
// The state has the value of the configuration that was written last, and not
// what the router shows: an unchanged configuration then plans nothing, and a
// changed one is seen. An empty value means that nobody knows what was written:
// after an import, and in the state of a release up to 2.14.0, which has what
// the clock showed at the last refresh. Such a value is put into the state and
// not written: the configuration may be the same for months, and the write would
// set the clock back.
var systemClockRunning = []string{"date", "time"}

const systemClockNote = "It is written when the resource is created and when the value changes in the configuration. The clock then " +
	"runs on, and the attribute keeps the value: no plan shows the time that passes, or a clock that was set outside " +
	"Terraform. To write the same value again use `terraform apply -replace`. Left out, nothing is written, and the " +
	"attribute does not have the current value. After an import, and with the state of a release up to 2.14.0, the provider does not know " +
	"what was written: the next plan shows the value as a change, and the apply only puts it into the state, with a warning."

func ResourceSystemClock() *schema.Resource {
	resSchema := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/system/clock"),
		MetaId:           PropId(Id),
		"date": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Date, for example `2026-12-24`. RouterOS 7.25 refuses a date that is older than its own build. " + systemClockNote,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"dst_active": {
			Type:        schema.TypeBool,
			Computed:    true,
			Description: `This property has the value yes while daylight saving time of the current time zone is active.`,
		},
		"gmt_offset": {
			Type:     schema.TypeString,
			Computed: true,
			Description: `This is the current value of GMT offset used by the system, after applying base time zone ` +
				`offset and active daylight saving time offset.`,
		},
		"time": {
			Type:             schema.TypeString,
			Optional:         true,
			Description:      "Time, for example `17:58:11`, in the time zone of `time_zone_name`. " + systemClockNote,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"time_zone_autodetect": {
			Type:             schema.TypeBool,
			Optional:         true,
			Description:      `Feature available from v6.27. If enabled, the time zone will be set automatically.`,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
		"time_zone_name": {
			Type:     schema.TypeString,
			Optional: true,
			Description: `Name of the time zone. As most of the text values in RouterOS, this value is case ` +
				`sensitive. Special value manual applies ` +
				`[manually configured GMT offset](https://wiki.mikrotik.com/wiki/Manual:System/Time#Manual_time_zone_configuration), ` +
				`which by default is 00:00 with no daylight saving time.`,
			DiffSuppressFunc: AlwaysPresentNotUserProvided,
		},
	}

	return &schema.Resource{
		CreateContext: systemClockWrite(resSchema),
		ReadContext:   systemClockRead(resSchema),
		UpdateContext: systemClockWrite(resSchema),
		DeleteContext: DefaultSystemDelete(resSchema),

		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},

		Schema:        resSchema,
		SchemaVersion: 1,
		StateUpgraders: []schema.StateUpgrader{
			{
				Version: 0,
				Type:    (&schema.Resource{Schema: resSchema}).CoreConfigSchema().ImpliedType(),
				Upgrade: func(_ context.Context, state map[string]interface{}, _ interface{}) (map[string]interface{}, error) {
					for _, attribute := range systemClockRunning {
						delete(state, attribute)
					}
					return state, nil
				},
			},
		},
	}
}

func systemClockWrite(s map[string]*schema.Schema) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, metadata := TerraformResourceDataToMikrotik(s, d)

		var notWritten, keep []string
		for _, attribute := range systemClockRunning {
			if attributeConfigured(d, attribute) || d.Get(attribute) != "" {
				keep = append(keep, attribute)
			}
			before, _ := d.GetChange(attribute)
			changed := d.HasChange(attribute)
			if d.IsNewResource() || changed && before != "" {
				continue
			}
			delete(item, SnakeToKebab(attribute))
			if changed {
				notWritten = append(notWritten, attribute)
			}
		}

		// RouterOS takes the date and the time of a write in the time zone from before it, and then
		// changes the zone (measured on 7.25.3), so they go in a write of their own.
		clock := MikrotikItem{}
		for _, attribute := range systemClockRunning {
			field := SnakeToKebab(attribute)
			if v, ok := item[field]; ok {
				clock[field] = v
				delete(item, field)
			}
		}
		url := &URL{Path: metadata.Path}
		if m.(Client).GetTransport() == TransportREST {
			url.Path += "/set"
		}
		for _, write := range []MikrotikItem{item, clock} {
			if len(write) == 0 {
				continue
			}
			if err := m.(Client).SendRequest(crudPost, url, write, nil); err != nil {
				d.Partial(true) // the state must not have the values that were not written
				return diag.FromErr(err)
			}
		}

		diags := systemClockReadExcept(ctx, s, d, m, keep)
		if len(notWritten) > 0 { // also when the read failed: the state has the values
			diags = append(diags, diag.Diagnostic{
				Severity: diag.Warning,
				Summary:  "The clock was not set: " + strings.Join(notWritten, " and ") + " only went into the state",
				Detail: "The resource was imported, or its state is from a release up to 2.14.0. The provider does not know whether " +
					"the value is new, and an old one would set the clock back. Changes from now on are written. To write this " +
					"value, use terraform apply -replace.",
			})
		}
		return diags
	}
}

func systemClockRead(s map[string]*schema.Schema) schema.ReadContextFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		return systemClockReadExcept(ctx, s, d, m, systemClockRunning)
	}
}

// systemClockReadExcept reads the clock and keeps the values of the attributes keep.
func systemClockReadExcept(ctx context.Context, s map[string]*schema.Schema, d *schema.ResourceData, m interface{},
	keep []string) diag.Diagnostics {
	values := map[string]interface{}{}
	for _, attribute := range keep {
		values[attribute] = d.Get(attribute)
	}
	diags := SystemResourceRead(ctx, s, d, m)
	if diags.HasError() {
		return diags
	}
	for attribute, value := range values {
		if err := d.Set(attribute, value); err != nil {
			return append(diags, diag.FromErr(err)...)
		}
	}
	return diags
}
