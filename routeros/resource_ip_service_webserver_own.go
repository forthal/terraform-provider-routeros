package routeros

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const webserverPath = "/ip/service/webserver"

// webserverNeedsIndex are the parts of the web server that turn the start page on, over HTTP and over HTTPS. Each write
// that has one of them as yes does so, also one that says index = no, and one that changes nothing (measured on 7.24.8,
// 7.25.3 and 7.26rc4).
var webserverNeedsIndex = map[string][]string{
	"index_plain":  {"webfig_plain", "graphs_plain"},
	"index_secure": {"webfig_secure", "graphs_secure"},
}

// webserverIndexDiff refuses to turn the start page off while WebFig or the graphs are on. The router would turn it on
// again with each write, and the manual says that the setting has no effect then.
func webserverIndexDiff(_ context.Context, d *schema.ResourceDiff, m interface{}) error {
	config := d.GetRawConfig()
	if !config.IsKnown() || config.IsNull() {
		return nil
	}
	var errs []error
	for _, index := range []string{"index_plain", "index_secure"} {
		if v := config.GetAttr(index); !v.IsKnown() || v.IsNull() || v.True() {
			continue
		}
		var on []string
		for _, part := range webserverNeedsIndex[index] {
			why, err := webserverPartOn(d, m, part)
			if err != nil {
				return err
			}
			if why != "" {
				on = append(on, part+" "+why)
			}
		}
		if len(on) > 0 {
			errs = append(errs, fmt.Errorf("%[1]s = false has no effect while WebFig or the graphs are on over the same protocol, and RouterOS "+
				"turns the start page on again: %[2]s. Remove %[1]s, or set %[3]s = false. %[4]s", index, strings.Join(on, ", and "),
				strings.Join(webserverNeedsIndex[index], " = false and "), destroyRefused))
		}
	}
	return errors.Join(errs...)
}

// webserverPartOn says why a part of the web server is on after the apply, or nothing. What the plan does not know yet is
// not on: the apply plans again.
func webserverPartOn(d *schema.ResourceDiff, m interface{}, part string) (string, error) {
	if v := d.GetRawConfig().GetAttr(part); !v.IsKnown() {
		return "", nil
	} else if !v.IsNull() {
		if v.True() {
			return "is true", nil
		}
		return "", nil
	}
	if state := d.GetRawState(); !state.IsNull() && !state.GetAttr(part).IsNull() {
		return "comes on, as its line was removed or is missing after an import", nil
	}
	item, ok, err := readForDiff(m, webserverPath, part)
	if err != nil || !ok || !BoolFromMikrotikJSON(item[SnakeToKebab(part)]) {
		return "", err
	}
	return "is on, on the router", nil
}

// refusedFalses are those of the names, attributes that are false only on the router, whose false webserverIndexDiff would
// refuse in the configuration, also with each other of them written as false.
func refusedFalses(path string, config cty.Value, names []string) (refused []string) {
	if path != webserverPath {
		return nil
	}
	for _, name := range names {
		if slices.ContainsFunc(webserverNeedsIndex[name], func(part string) bool {
			v := config.GetAttr(part)
			return v.IsNull() && !slices.Contains(names, part) || !v.IsNull() && (!v.IsKnown() || v.True())
		}) {
			refused = append(refused, name)
		}
	}
	slices.Sort(refused)
	return refused
}

// writeWebserver keeps a start page off that is off only on the router: a write with WebFig or the graphs turns it on,
// and one with the start page alone turns it off again.
func writeWebserver(s map[string]*schema.Schema) func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		item, _ := TerraformResourceDataToMikrotik(s, d)
		c := m.(Client)
		var turnedOn []string
		for _, index := range []string{"index_plain", "index_secure"} {
			if _, configured := item[SnakeToKebab(index)]; configured {
				continue
			}
			for _, part := range webserverNeedsIndex[index] {
				if BoolFromMikrotikJSON(item[SnakeToKebab(part)]) {
					turnedOn = append(turnedOn, SnakeToKebab(index))
					break
				}
			}
		}
		off := MikrotikItem{}
		if len(turnedOn) > 0 {
			before := MikrotikItem{}
			if err := c.SendRequest(crudRead, &URL{Path: webserverPath}, nil, &before); err != nil {
				return diag.FromErr(fmt.Errorf("nothing was written, as RouterOS can turn the start page on, and reading it failed: %w", err))
			}
			for _, index := range turnedOn {
				if v, ok := before[index]; ok && !BoolFromMikrotikJSON(v) {
					off[index] = BoolToMikrotikJSON(false)
				}
			}
		}
		diags := SystemResourceCreateUpdate(ctx, s, d, m)
		if len(off) == 0 {
			return diags
		}
		// Also after an error: the write can be done, and only its answer lost.
		url := webserverPath
		if c.GetTransport() == TransportREST {
			url += "/set"
		}
		if err := c.SendRequest(crudPost, &URL{Path: url}, off, nil); err != nil {
			if d.IsNewResource() {
				d.SetId("") // Or Terraform would want to destroy it first, which prevent_destroy forbids.
			}
			return append(diags, diag.FromErr(fmt.Errorf("the start page of the web server was off on the router, RouterOS turns it on with WebFig "+
				"or the graphs, and turning it off again failed. No plan shows it, as it is not in the configuration. Look at %s, and turn "+
				"it off there: %w", webserverPath, err))...)
		}
		return diags
	}
}
