package routeros

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// smbDirectoryEqual is true for a directory with and without the / in front. A / alone is
// all files of the router, and no directory is the one called as the share: these two are
// not equal.
func smbDirectoryEqual(_, old, new string, _ *schema.ResourceData) bool {
	return old == new || old != "" && new != "" && strings.TrimPrefix(old, "/") == strings.TrimPrefix(new, "/")
}
