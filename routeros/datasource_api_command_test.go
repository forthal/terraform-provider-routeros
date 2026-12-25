package routeros

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testDatasourceApiCommand = "data.routeros_api_command."

func TestAccDatasourceApiCommandTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccDatasourceApiCommandConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testDatasourceApiCommand+"interfaces"),
							resource.TestCheckResourceAttrSet(testDatasourceApiCommand+"interfaces", "result.0.name"),
							resource.TestCheckResourceAttrSet(testDatasourceApiCommand+"interfaces", "result.0..id"),
							// count-only answers with one value instead of rows: one row with 'ret'.
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"interface_count", "result.#", "1"),
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"interface_count", "result.0.%", "1"),
							testAccCheckApiCommandCount(testDatasourceApiCommand+"interface_count", testDatasourceApiCommand+"interfaces"),
							// count-only with a query word.
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"bridge_count", "result.0.ret", "1"),
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"none_count", "result.#", "1"),
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"none_count", "result.0.ret", "0"),
							// A query that matches nothing gives no rows.
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"none", "result.#", "0"),
							// Query words and .proplist.
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"bridge", "result.#", "1"),
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"bridge", "result.0.%", "2"),
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"bridge", "result.0.name", "bridge"),
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"bridge", "result.0.type", "bridge"),
							// An OR of two query words.
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"bridge_or_lo", "result.#", "2"),
							// A menu with one item, path with a trailing /print.
							resource.TestCheckResourceAttr(testDatasourceApiCommand+"resource", "result.#", "1"),
							resource.TestCheckResourceAttrSet(testDatasourceApiCommand+"resource", "result.0.version"),
						),
					},
					{
						// Only print can run: a command in the path becomes
						// '<command>/print', which RouterOS does not have.
						Config:      testAccDatasourceApiCommandPathConfig("/system/identity/set", `["name=changed-by-api-command"]`),
						ExpectError: regexp.MustCompile(`no such command`),
					},
					{
						Config:      testAccDatasourceApiCommandPathConfig("/ip/address print", `[]`),
						ExpectError: regexp.MustCompile(`is not a RouterOS menu`),
					},
					{
						Config:      testAccDatasourceApiCommandPathConfig("/interface", `["file=x"]`),
						ExpectError: regexp.MustCompile(`argument "file" of print is not allowed`),
					},
					{
						Config:      testAccDatasourceApiCommandPathConfig("/interface", `["follow"]`),
						ExpectError: regexp.MustCompile(`argument "follow" of print is not allowed`),
					},
					{
						Config:      testAccDatasourceApiCommandPathConfig("/interface", `[".tag=1"]`),
						ExpectError: regexp.MustCompile(`neither a query word`),
					},
					{
						// The identity is unchanged after the step that tried to set it;
						// a valid configuration last, for the destroy after the test.
						Config: testAccDatasourceApiCommandPathConfig("/system/identity", `[]`),
						Check: resource.TestCheckResourceAttrWith(testDatasourceApiCommand+"test", "result.0.name",
							func(v string) error {
								if v == "changed-by-api-command" {
									return fmt.Errorf("the identity was changed")
								}
								return nil
							}),
					},
				},
			})
		})
	}
}

// testAccCheckApiCommandCount checks that count-only counted as many rows as
// a plain print returned.
func testAccCheckApiCommandCount(count, rows string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		c, ok := s.RootModule().Resources[count]
		if !ok {
			return fmt.Errorf("not found: %s", count)
		}
		r, ok := s.RootModule().Resources[rows]
		if !ok {
			return fmt.Errorf("not found: %s", rows)
		}
		ret := c.Primary.Attributes["result.0.ret"]
		n := r.Primary.Attributes["result.#"]
		if _, err := strconv.Atoi(ret); err != nil || ret != n {
			return fmt.Errorf("count-only answered %q, print returned %s rows", ret, n)
		}
		return nil
	}
}

func testAccDatasourceApiCommandConfig() string {
	return providerConfig + `

data "routeros_api_command" "interfaces" {
  path = "/interface"
}

data "routeros_api_command" "interface_count" {
  path  = "/interface"
  words = ["count-only"]
}

data "routeros_api_command" "bridge_count" {
  path  = "/interface"
  words = ["=count-only=", "?name=bridge"]
}

data "routeros_api_command" "none_count" {
  path  = "/interface"
  words = ["count-only", "?name=no-such-interface"]
}

data "routeros_api_command" "none" {
  path  = "/interface"
  words = ["?name=no-such-interface"]
}

data "routeros_api_command" "bridge" {
  path  = "/interface"
  words = ["?name=bridge", ".proplist=name,type"]
}

data "routeros_api_command" "bridge_or_lo" {
  path  = "/interface"
  words = ["?name=bridge", "?name=lo", "?#|", ".proplist=name"]
}

data "routeros_api_command" "resource" {
  path = "/system/resource/print"
}
`
}

func testAccDatasourceApiCommandPathConfig(path, words string) string {
	return providerConfig + fmt.Sprintf(`

data "routeros_api_command" "test" {
  path  = %q
  words = %s
}
`, path, words)
}
