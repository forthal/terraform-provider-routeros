package routeros

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/convert"
	ctyjson "github.com/hashicorp/go-cty/cty/json"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	zctyjson "github.com/zclconf/go-cty/cty/json"
)

var reTerraformBlock = regexp.MustCompile("(?s)```terraform\n(.*?)```")

// upgradeGuideBlocks are the Terraform examples of the upgrade guide.
func upgradeGuideBlocks(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../templates/guides/upgrade_2_8.md")
	if err != nil {
		t.Fatal(err)
	}
	var blocks []string
	for _, m := range reTerraformBlock.FindAllStringSubmatch(string(b), -1) {
		blocks = append(blocks, m[1])
	}
	return blocks
}

// The provider takes every "after" example of the upgrade guide, and refuses every "before" example. An example
// with only an attribute is one of a firewall rule. Values that are not constants, such as var.ports, are skipped.
func TestUpgradeGuideExamples(t *testing.T) {
	rule := map[string]cty.Value{"chain": cty.StringVal("forward"), "action": cty.StringVal("accept")}
	checked := map[bool]int{}
	for _, block := range upgradeGuideBlocks(t) {
		before := strings.HasPrefix(block, "# before")
		if !before && !strings.HasPrefix(block, "# after") {
			continue
		}
		title, _, _ := strings.Cut(block, "\n\n")
		f, diags := hclsyntax.ParseConfig([]byte(block), "guide.tf", hcl.InitialPos)
		if diags.HasErrors() {
			t.Fatalf("%v\n%s", diags, block)
		}
		body := f.Body.(*hclsyntax.Body)
		check := func(name string, attrs hclsyntax.Attributes, base map[string]cty.Value) {
			values := map[string]cty.Value{}
			for k, v := range base {
				values[k] = v
			}
			for k, a := range attrs {
				v, diags := a.Expr.Value(nil)
				if diags.HasErrors() {
					return
				}
				js, err := zctyjson.Marshal(v, v.Type())
				if err != nil {
					t.Fatal(err)
				}
				ty, err := ctyjson.ImpliedType(js)
				if err != nil {
					t.Fatal(err)
				}
				if values[k], err = ctyjson.Unmarshal(js, ty); err != nil {
					t.Fatal(err)
				}
			}
			checked[before]++
			err := validateExample(t, name, values)
			if before && err == nil {
				t.Errorf("the provider takes this example, so it needs no change:\n%s", title)
			}
			if !before && err != nil {
				t.Errorf("%v:\n%s", err, title)
			}
		}
		if len(body.Attributes) > 0 {
			name := "routeros_ip_firewall_filter"
			if _, ok := body.Attributes["headers"]; ok {
				name = "routeros_ipv6_firewall_filter"
			}
			check(name, body.Attributes, rule)
		}
		for _, b := range body.Blocks {
			if b.Type == "resource" {
				check(b.Labels[0], b.Body.Attributes, nil)
			}
		}
	}
	if checked[true] < 5 || checked[false] != checked[true] {
		t.Errorf("%d examples before and %d after checked, want the same number, at least 5", checked[true], checked[false])
	}
}

// validateExample does what terraform validate does for a resource: the type of each value, the required attributes
// and the checks of the provider.
func validateExample(t *testing.T, name string, values map[string]cty.Value) error {
	t.Helper()
	p := Provider()
	r := p.ResourcesMap[name]
	if r == nil {
		return fmt.Errorf("no resource %s", name)
	}
	ty := r.CoreConfigSchema().ImpliedType()
	config := nullAttributes(ty)
	for k, v := range values {
		if !ty.HasAttribute(k) {
			return fmt.Errorf("%s has no %s", name, k)
		}
		var err error
		if config[k], err = convert.Convert(v, ty.AttributeType(k)); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	for k, a := range r.CoreConfigSchema().Attributes {
		if a.Required && config[k].IsNull() {
			return fmt.Errorf("%s is missing", k)
		}
	}
	b, err := msgpack.Marshal(cty.ObjectVal(config), ty)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := schema.NewGRPCProviderServer(p).ValidateResourceTypeConfig(context.Background(),
		&tfprotov5.ValidateResourceTypeConfigRequest{TypeName: name, Config: &tfprotov5.DynamicValue{MsgPack: b}})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		return fmt.Errorf("%s: %s", d.Summary, d.Detail)
	}
	return nil
}

// The expressions of the upgrade guide for texts and lists, run by Terraform.
func TestUpgradeGuideConversions(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	if os.Getenv(resource.EnvTfAcc) != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	// The one example of the guide with only locals that has the text in it.
	example := func(text string) string {
		t.Helper()
		var found []string
		for _, b := range upgradeGuideBlocks(t) {
			if strings.HasPrefix(b, "locals {") && strings.Contains(b, text) {
				found = append(found, b)
			}
		}
		if len(found) != 1 {
			t.Fatalf("%d examples of the guide have %q, want 1", len(found), text)
		}
		return found[0]
	}
	var after string
	for _, b := range upgradeGuideBlocks(t) {
		if strings.HasPrefix(b, "# after\nlocals {") && strings.Contains(b, "any_port") {
			after, _, _ = strings.Cut(b, "\n\n")
		}
	}
	if after == "" {
		t.Fatal("the guide has no comparison of a list any more")
	}
	toList, toHotspot := example("ports_negated"), example("var.hotspot")
	toText := strings.ReplaceAll(example("web_text"), "routeros_ip_firewall_filter.web.dst_port", "var.ports")

	var steps []resource.TestStep
	for _, c := range []struct{ block, variable, value, output, want string }{
		{toList, "ports = string", `null`, "local.ports", `null`},
		{toList, "ports = string", `""`, "local.ports", `[]`},
		{toList, "ports = string", `"80"`, "local.ports", `["80"]`},
		{toList, "ports = string", `"80, 443"`, "local.ports", `["80","443"]`},
		{toList, "ports = string", `"!80,443"`, "local.ports", `["!80","!443"]`},
		{toList, "ports = string", `" ! 80 , 443 "`, "local.ports", `["!80","!443"]`},

		{toHotspot, "hotspot = string", `null`, "local.hotspot", `null`},
		{toHotspot, "hotspot = string", `""`, "local.hotspot", `[]`},
		{toHotspot, "hotspot = string", `"!auth, from-client"`, "local.hotspot", `["!auth","from-client"]`},

		{toText, "ports = set(string)", `null`, "local.web_text", `""`},
		{toText, "ports = set(string)", `[]`, "local.web_text", `""`},
		{toText, "ports = set(string)", `["80", "443"]`, "local.web_text", `"443,80"`},
		{toText, "ports = set(string)", `["!80", "!443"]`, "local.web_text", `"!443,80"`},

		{after, "ports = set(string)", `["80"]`, "[local.any_port, local.only_80]", `[false,true]`},
		{after, "ports = set(string)", `["80", "443"]`, "[local.any_port, local.only_80]", `[false,false]`},
		{after, "ports = set(string)", `[]`, "[local.any_port, local.only_80]", `[true,false]`},
		{"", "ports = set(string)", `null`, `[try(length(var.ports), 0), try(contains(var.ports, "80"), false)]`, `[0,false]`},
		{"", "ports = set(string)", `["80", "443"]`, `[try(length(var.ports), 0), try(contains(var.ports, "80"), false)]`, `[2,true]`},
		{"", "headers = list(string)", `["dst:contains"]`, `var.headers == tolist(["dst:contains"])`, `true`},
	} {
		name, ty, _ := strings.Cut(c.variable, " = ")
		steps = append(steps, resource.TestStep{
			Config: fmt.Sprintf("variable %q {\n  type = %s\n  default = %s\n}\n%s\noutput \"result\" {\n  value = jsonencode(%s)\n}\n",
				name, ty, c.value, c.block, c.output),
			Check: resource.TestCheckOutput("result", c.want),
		})
	}
	testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: steps})
}
