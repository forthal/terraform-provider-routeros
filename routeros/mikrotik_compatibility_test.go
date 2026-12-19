package routeros

import (
	"maps"
	"testing"
)

func TestCompatWriteFields(t *testing.T) {
	tests := []struct {
		name string
		path string
		in   MikrotikItem
		want MikrotikItem
	}{
		{"ssh", "/ip/ssh",
			MikrotikItem{"allow-none-crypto": "yes", "always-allow-password-login": "yes"},
			MikrotikItem{"password-authentication": "yes"}},
		{"ssh password login off", "/ip/ssh",
			MikrotikItem{"always-allow-password-login": "no", "strong-crypto": "yes"},
			MikrotikItem{"password-authentication": "yes-if-no-key", "strong-crypto": "yes"}},
		{"bridge priority decimal", "/interface/bridge/port",
			MikrotikItem{"priority": "80"},
			MikrotikItem{"priority": "0x50"}},
		{"bridge priority hex", "/interface/bridge/port",
			MikrotikItem{"priority": "0x80"},
			MikrotikItem{"priority": "0x80"}},
		{"logging bsd-syslog", "/system/logging/action",
			MikrotikItem{"bsd-syslog": "no", "name": "a"},
			MikrotikItem{"name": "a"}},
		{"bgp removed parameters", "/routing/bgp/template",
			MikrotikItem{"input.accept-unknown": "", "cluster-id": "0.0.0.0", "router-id": "1.1.1.1",
				"input.ignore-as-path-len": "yes", "name": "t"},
			MikrotikItem{"name": "t"}},
		{"bgp add-path-out not configured", "/routing/bgp/connection",
			MikrotikItem{"add-path-out": "none", "name": "c"},
			MikrotikItem{"name": "c"}},
		{"ovpn server", "/interface/ovpn-server/server",
			MikrotikItem{"enabled": "no", "name": "s"},
			MikrotikItem{"disabled": "yes", "name": "s"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := maps.Clone(tt.in)
			compatWriteFields(got, tt.path, nil)
			if !maps.Equal(got, tt.want) {
				t.Errorf("compatWriteFields() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompatReadFields(t *testing.T) {
	tests := []struct {
		name string
		path string
		in   MikrotikItem
		want MikrotikItem
	}{
		{"ssh yes", "/ip/ssh",
			MikrotikItem{"password-authentication": "yes"},
			MikrotikItem{"always-allow-password-login": "yes"}},
		{"ssh yes-if-no-key", "/ip/ssh",
			MikrotikItem{"password-authentication": "yes-if-no-key"},
			MikrotikItem{"always-allow-password-login": "no"}},
		{"ovpn server", "/interface/ovpn-server/server",
			MikrotikItem{"disabled": "true", "name": "s"},
			MikrotikItem{"enabled": "no", "name": "s"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := maps.Clone(tt.in)
			got := compatReadFields(in, tt.path, nil)
			if !maps.Equal(got, tt.want) {
				t.Errorf("compatReadFields() = %v, want %v", got, tt.want)
			}
			if !maps.Equal(in, tt.in) {
				t.Errorf("compatReadFields() changed its input: %v", in)
			}
		})
	}
}
