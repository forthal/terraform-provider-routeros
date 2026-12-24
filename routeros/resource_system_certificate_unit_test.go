package routeros

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// certificateTestClient is a router that takes an import and then has the
// certificates items.
type certificateTestClient struct{ items []MikrotikItem }

func (certificateTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (certificateTestClient) GetTransport() TransportType  { return TransportREST }
func (c certificateTestClient) SendRequest(method crudMethod, _ *URL, _ MikrotikItem, result interface{}) error {
	if method == crudRead {
		*result.(*[]MikrotikItem) = c.items
	}
	return nil
}

func TestCertificateImportErrorsNameTheCertificate(t *testing.T) {
	r := ResourceSystemCertificate()
	for want, items := range map[string][]MikrotikItem{
		`no certificate with the name "web"`:            nil,
		`more than one certificate with the name "web"`: {{".id": "*1"}, {".id": "*2"}},
	} {
		// The other attributes compare with the raw configuration, which this helper lacks.
		attrs := map[string]*schema.Schema{"name": r.Schema["name"], "import": r.Schema["import"]}
		d := schema.TestResourceDataRaw(t, attrs, map[string]interface{}{
			"name": "web", "import": []interface{}{map[string]interface{}{"cert_file_name": "web.pem"}},
		})
		diags := r.CreateContext(context.Background(), d, certificateTestClient{items})
		if len(diags) != 1 || !strings.Contains(diags[0].Summary, want) {
			t.Errorf("%v, want %s", diags, want)
		}
	}
}
