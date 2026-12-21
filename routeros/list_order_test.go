package routeros

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testCheckRouterItemList reads the resource from the router and checks the
// values of one of its list attributes (RouterOS name): in this order when
// ordered, in any order otherwise. The tests of list_order_gen_test.go
// (tools/schema_changes -list-tests) use it.
func testCheckRouterItemList(name, resourcePath, attr string, want []string, ordered bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(name, resourcePath, &item)(s); err != nil {
			return err
		}
		var got []string
		if v := item[attr]; v != "" {
			got = strings.Split(v, ",")
		}
		w := slices.Clone(want)
		if !ordered {
			slices.Sort(got)
			slices.Sort(w)
		}
		if !slices.Equal(got, w) {
			return fmt.Errorf("%s: RouterOS reports %s = %q, want %q", name, attr, item[attr], strings.Join(want, ","))
		}
		return nil
	}
}
