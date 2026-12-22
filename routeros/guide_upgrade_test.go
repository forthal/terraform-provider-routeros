package routeros

import (
	"context"
	"encoding/json"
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

// The conversions of the upgrade guide between a text and a list, run by Terraform.
func TestUpgradeGuideConversions(t *testing.T) {
	var toList, toText string
	for _, b := range upgradeGuideBlocks(t) {
		switch {
		case strings.HasPrefix(b, "locals {") && strings.Contains(b, "split("):
			toList = b
		case strings.HasPrefix(b, "locals {") && strings.Contains(b, "join("):
			toText = strings.ReplaceAll(b, "routeros_ip_firewall_filter.web.dst_port", "var.ports")
		}
	}
	if toList == "" || toText == "" || !strings.Contains(toText, "var.ports") {
		t.Fatal("the guide does not have the conversions any more")
	}
	var steps []resource.TestStep
	step := func(block, ty, value, output, want string) {
		steps = append(steps, resource.TestStep{
			Config: fmt.Sprintf("variable \"ports\" {\n  type = %s\n  default = %s\n}\n%s\noutput \"result\" {\n  value = jsonencode(%s)\n}\n",
				ty, value, block, output),
			Check: resource.TestCheckOutput("result", want),
		})
	}
	for text, want := range map[string]string{
		`null`: `null`, `""`: `[]`, `"80"`: `["80"]`, `"80,443"`: `["80","443"]`, `"80, 443"`: `["80","443"]`,
		`"!80,443"`: `["!80","!443"]`, `" ! 80 , 443 "`: `["!80","!443"]`,
	} {
		step(toList, "string", text, "local.ports", want)
	}
	for list, want := range map[string]string{
		`[]`: ``, `["80", "443"]`: `443,80`, `["!80", "!443"]`: `!443,80`, `["!80"]`: `!80`,
	} {
		js, _ := json.Marshal(want)
		step(toText, "set(string)", list, "local.text", string(js))
	}
	if os.Getenv(resource.EnvTfAcc) != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	resource.UnitTest(t, resource.TestCase{ProviderFactories: testAccProviderFactories, Steps: steps})
}
