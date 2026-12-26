package routeros

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccUserManagerSettingsTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleUserManagerSettings, lifecycleOwn{
		config: lifecycleCertificates,
		values: map[string]ownValue{"certificate": lifecycleCertificate, "radsec_certificate": lifecycleCertificate},
	})
}

func TestAccUserManagerAdvancedTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleUserManagerAdvanced)
}

func TestAccUserManagerAttributeTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleUserManagerAttribute)
}

func TestAccUserManagerDatabaseTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleUserManagerDatabase, lifecycleOwn{
		before: []ownFunc{{
			why: "the database leaves its files in every directory it was in",
			run: func(t *testing.T) { testRemoveFiles(t, "lifecycle-um-") },
		}},
	})
}

// testRemoveFiles removes the files and directories whose names start with
// prefix when the test ends, the content of a directory first.
func testRemoveFiles(t *testing.T, prefix string) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		return // No router.
	}
	t.Cleanup(func() {
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Errorf("removing the files %s*: %v", prefix, err)
			return
		}
		defer closeClient()
		files, err := ReadItems(nil, "/file", c)
		if err != nil {
			t.Errorf("removing the files %s*: %v", prefix, err)
			return
		}
		slices.SortFunc(*files, func(a, b MikrotikItem) int { return len(b["name"]) - len(a["name"]) })
		for _, f := range *files {
			if !strings.HasPrefix(f["name"], prefix) {
				continue
			}
			if err := DeleteItem(&ItemId{Id, f[".id"]}, "/file", c); err != nil {
				t.Errorf("removing the file %s: %v", f["name"], err)
			}
		}
	})
}
