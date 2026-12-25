package routeros

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func TestWaitForNtpKey(t *testing.T) {
	const unknown = "from RouterOS device: input does not match any value of auth-key"
	for name, c := range map[string]struct {
		answers []string // the last one again and again, "" is no error
		tries   int      // 0: until the time is over
		want    string
	}{
		"known":           {[]string{""}, 1, ""},
		"known later":     {[]string{unknown, unknown, ""}, 3, ""},
		"another refusal": {[]string{"from RouterOS device: input does not match any value of interface"}, 1, "from RouterOS device: input does not match any value of interface"},
		"later another":   {[]string{unknown, "from RouterOS device: failure: such server already exists"}, 2, "from RouterOS device: failure: such server already exists"},
		"never known":     {[]string{unknown}, 0, unknown},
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
				r := waitForNtpKeyUpTo(&schema.Resource{CreateContext: send, UpdateContext: send}, 3*time.Second)
				run := func() diag.Diagnostics { return r.CreateContext(t.Context(), nil, nil) }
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
