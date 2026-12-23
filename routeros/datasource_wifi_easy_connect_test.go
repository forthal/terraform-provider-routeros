package routeros

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testDatasourceWiFiEasyConnect = "data.routeros_wifi_easy_connect.test"

func TestAccDatasourceWiFiEasyConnectTest_basic(t *testing.T) {
	t.Run("QR Code", func(t *testing.T) {
		resource.Test(t, resource.TestCase{
			PreCheck:          func() { testAccPreCheck(t) },
			ProviderFactories: testAccProviderFactories,
			Steps: []resource.TestStep{
				{
					Config: testAccDatasourceWiFiEasyConnectConfig(),
					Check: resource.ComposeTestCheckFunc(
						testResourcePrimaryInstanceId(testDatasourceWiFiEasyConnect),
					),
				},
			},
		})

	})
}

func testAccDatasourceWiFiEasyConnectConfig() string {
	return providerConfig + `

data "routeros_wifi_easy_connect" "test" {
  type     = "WPA2"
  ssid     = "test"
  password = "password12345"
}
`
}

// The ID, which Terraform shows, does not depend on the password. The QR code does.
func TestWiFiEasyConnectIdHasNoPassword(t *testing.T) {
	read := func(ssid, password string) (id, code string) {
		r := DatasourceWiFiEasyConnect()
		d := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{"type": "WPA2", "ssid": ssid, "password": password})
		if diags := r.ReadContext(context.Background(), d, nil); diags.HasError() {
			t.Fatal(diags)
		}
		return d.Id(), d.Get("qr_code").(string)
	}
	id, code := read("a", "password1")
	if other, otherCode := read("a", "password2"); id == "" || other != id || otherCode == code {
		t.Errorf("another password: ID %q, was %q, same QR code: %v", other, id, otherCode == code)
	}
	if other, _ := read("b", "password1"); other == id {
		t.Errorf("two networks have the ID %q", id)
	}
}
