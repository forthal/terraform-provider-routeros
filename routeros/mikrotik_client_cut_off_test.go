package routeros

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// An answer that is cut off after its headers is an error, and not the answer that the resource does not exist, which
// would take it out of the state.
func TestRESTAnswerCutOff(t *testing.T) {
	setTestRouterOSVersion(t, "7.25.3")
	for _, tt := range []struct {
		name, body string
		status     int
		cut        bool
	}{
		{"nothing after the headers", "", http.StatusOK, true},
		{"part of the item", `[{".id":"*1","na`, http.StatusOK, true},
		{"part of an error", `{"detail":"Sess`, http.StatusBadRequest, true},
		{"complete", `[]`, http.StatusOK, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				length := len(tt.body)
				if tt.cut {
					length += 50
				}
				w.Header().Set("Content-Length", fmt.Sprint(length))
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))
			defer server.Close()
			c := &RestClient{ctx: t.Context(), HostURL: server.URL, Transport: TransportREST, Client: server.Client()}

			r := ResourceInterfaceVlan()
			d := r.Data(&terraform.InstanceState{ID: "*1", Attributes: map[string]string{"name": "vlan1"}})
			diags := r.ReadContext(t.Context(), d, c)
			if diags.HasError() != tt.cut || (d.Id() == "*1") != tt.cut {
				t.Errorf("id %q in the state, errors: %v", d.Id(), diags)
			}
			// As with any other lost connection, what may be tried again is.
			if _, err := ReadItems(&ItemId{Id, "*1"}, "/interface/vlan", c); tt.cut != (err != nil && transportError(err)) {
				t.Errorf("error %v", err)
			}
		})
	}
}
