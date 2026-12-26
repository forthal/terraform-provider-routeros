package routeros

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const referenceUnknown = "from RouterOS device: input does not match any value of auth-key"

func TestWaitForReference(t *testing.T) {
	for name, c := range map[string]struct {
		answers []string // the last one again and again, "" is no error
		tries   int      // 0: until the time is over
		want    string
	}{
		"known":           {[]string{""}, 1, ""},
		"known later":     {[]string{referenceUnknown, referenceUnknown, ""}, 3, ""},
		"another refusal": {[]string{"from RouterOS device: input does not match any value of interface"}, 1, "from RouterOS device: input does not match any value of interface"},
		"later another":   {[]string{referenceUnknown, "from RouterOS device: failure: such server already exists"}, 2, "from RouterOS device: failure: such server already exists"},
		"a longer name":   {[]string{referenceUnknown + "-list"}, 1, referenceUnknown + "-list"},
		"more behind it":  {[]string{referenceUnknown + " (6)", ""}, 2, ""},
		"never known":     {[]string{referenceUnknown}, 0, referenceUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, method := range []string{"create", "update"} {
				tries := 0
				send := func(context.Context, *schema.ResourceData, any) diag.Diagnostics {
					answer := c.answers[min(tries, len(c.answers)-1)]
					tries++
					if answer == "" {
						return nil
					}
					return diag.Errorf("%s", answer)
				}
				r := waitForReferenceUpTo(&schema.Resource{CreateContext: send, UpdateContext: send}, "auth-key", "/system/ntp/key", 3*time.Second)
				run := func() diag.Diagnostics {
					return r.CreateContext(t.Context(), (&schema.Resource{}).TestResourceData(), nil)
				}
				if method == "update" {
					run = func() diag.Diagnostics { return r.UpdateContext(t.Context(), nil, nil) }
				}
				got := ""
				if diags := run(); len(diags) > 0 {
					got = diags[0].Summary
					if named := strings.Contains(diags[0].Detail, "/system/ntp/key"); named != (c.tries == 0) {
						t.Errorf("%s: the error says %q", method, diags[0].Detail)
					}
				}
				if got != c.want || c.tries > 0 && tries != c.tries || c.tries == 0 && tries < 2 {
					t.Errorf("%s: %q after %d tries, want %q after %d", method, got, tries, c.want, c.tries)
				}
			}
		})
	}
}

// What the last request did is never lost: neither when Terraform is stopped, nor when RouterOS takes longer than the wait.
func TestWaitForReferenceLastAnswer(t *testing.T) {
	for name, c := range map[string]struct {
		cancel bool
		takes  time.Duration
		answer string
	}{
		"stopped, and refused":       {true, 0, referenceUnknown},
		"stopped, and done":          {true, 50 * time.Millisecond, ""},
		"slow, and refused":          {false, 50 * time.Millisecond, referenceUnknown},
		"slow, and done":             {false, 50 * time.Millisecond, ""},
		"slow, and refused for good": {false, 50 * time.Millisecond, "from RouterOS device: failure: such server already exists"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ended := 0
			send := func(context.Context, *schema.ResourceData, any) diag.Diagnostics {
				if c.cancel {
					cancel()
				}
				time.Sleep(c.takes)
				ended++
				if c.answer == "" {
					return nil
				}
				return diag.Errorf("%s", c.answer)
			}
			timeout := time.Millisecond
			if c.cancel {
				timeout = time.Minute
			}
			r := waitForReferenceUpTo(&schema.Resource{CreateContext: send, UpdateContext: send}, "auth-key", "/system/ntp/key", timeout)
			got := ""
			if diags := r.CreateContext(ctx, (&schema.Resource{}).TestResourceData(), nil); len(diags) > 0 {
				got = diags[0].Summary
			}
			if ended != 1 || got != c.answer {
				t.Errorf("%q after %d requests, want %q after one", got, ended, c.answer)
			}
		})
	}
}

// A create of several commands that has added its item, and is refused then, does not add it again. An update goes on.
func TestWaitForReferenceAddsOnce(t *testing.T) {
	d := (&schema.Resource{}).TestResourceData()
	created, updated := 0, 0
	r := waitForReferenceUpTo(&schema.Resource{
		CreateContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
			created++
			d.SetId("*1")
			return diag.Errorf("%s", referenceUnknown)
		},
		UpdateContext: func(context.Context, *schema.ResourceData, any) diag.Diagnostics {
			if updated++; updated > 1 {
				return nil
			}
			return diag.Errorf("%s", referenceUnknown)
		},
	}, "auth-key", "/system/ntp/key", time.Minute)
	if diags := r.CreateContext(t.Context(), d, nil); created != 1 || !diags.HasError() {
		t.Errorf("created %d times, want once and the refusal: %v", created, diags)
	}
	if diags := r.UpdateContext(t.Context(), d, nil); updated != 2 || diags.HasError() {
		t.Errorf("updated %d times, want twice: %v", updated, diags)
	}
}

// Both resources with auth_key wait, with a router that does not know the key twice, when it is created and changed.
func TestReferenceToNewItem(t *testing.T) {
	if os.Getenv("TF_ACC") != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	for menu, c := range map[string]struct {
		run      *lifecycleRun
		resource string
	}{
		"/system/ntp/client/servers": {&lifecycleRun{}, `resource "routeros_system_ntp_client_servers" "test" {
  address  = "192.0.2.1"`},
		"/system/ntp/server": {&lifecycleRun{lifecycle: lifecycle{path: "/system/ntp/server", settings: true}, schema: ResourceSystemNtpServer().Schema},
			`resource "routeros_system_ntp_server" "test" {
  enabled  = false`},
	} {
		t.Run(strings.TrimPrefix(menu, "/"), func(t *testing.T) {
			f := testFakeRouter(t, c.run)
			f.refuses = map[string]string{"auth-key=101": "input does not match any value of auth-key", "auth-key=102": "input does not match any value of auth-key"}
			asked := map[string]int{}
			f.broken = func(_, path string, item MikrotikItem) bool {
				if key := item["auth-key"]; key != "" && strings.HasPrefix(path, menu) {
					if asked[key]++; asked[key] > 2 {
						delete(f.refuses, "auth-key="+key)
					}
				}
				return false
			}
			step := func(key string) resource.TestStep {
				return resource.TestStep{
					Config: providerConfig + c.resource + "\n  auth_key = " + key + "\n}\n",
					Check: func(*terraform.State) error {
						if got := f.menus[menu][0]["auth-key"]; got != key || asked[key] != 3 {
							return fmt.Errorf("the router has the key %q after %d requests, want %q after 3", got, asked[key], key)
						}
						return nil
					},
				}
			}
			testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{step("101"), step("102")}})
		})
	}
}
