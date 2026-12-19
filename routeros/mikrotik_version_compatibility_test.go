package routeros

import (
	"maps"
	"testing"
)

func TestVersionedWriteFields(t *testing.T) {
	tests := []struct {
		name    string
		version string
		path    string
		in      MikrotikItem
		want    MikrotikItem
	}{
		{"unknown version", "", "/ip/ssh",
			MikrotikItem{"allow-none-crypto": "yes"},
			MikrotikItem{"allow-none-crypto": "yes"}},
		{"ssh before 7.17", "7.16.2", "/ip/ssh",
			MikrotikItem{"allow-none-crypto": "yes", "always-allow-password-login": "yes"},
			MikrotikItem{"allow-none-crypto": "yes", "always-allow-password-login": "yes"}},
		{"ssh 7.21", "7.21", "/ip/ssh",
			MikrotikItem{"allow-none-crypto": "yes", "always-allow-password-login": "yes"},
			MikrotikItem{"password-authentication": "yes"}},
		{"ssh 7.25 password login off", "7.25.3", "/ip/ssh",
			MikrotikItem{"always-allow-password-login": "no", "strong-crypto": "yes"},
			MikrotikItem{"password-authentication": "yes-if-no-key", "strong-crypto": "yes"}},
		{"bridge priority before 7.24", "7.23.8", "/interface/bridge/port",
			MikrotikItem{"priority": "80"},
			MikrotikItem{"priority": "80"}},
		{"bridge priority 7.24", "7.24", "/interface/bridge/port",
			MikrotikItem{"priority": "80"},
			MikrotikItem{"priority": "0x50"}},
		{"bridge priority already hex", "7.25.3", "/interface/bridge/port",
			MikrotikItem{"priority": "0x80"},
			MikrotikItem{"priority": "0x80"}},
		{"logging bsd-syslog 7.17", "7.17.2", "/system/logging/action",
			MikrotikItem{"bsd-syslog": "no", "name": "a"},
			MikrotikItem{"bsd-syslog": "no", "name": "a"}},
		{"logging bsd-syslog 7.18", "7.18", "/system/logging/action",
			MikrotikItem{"bsd-syslog": "no", "name": "a"},
			MikrotikItem{"name": "a"}},
		{"bgp 7.19", "7.19.6", "/routing/bgp/connection",
			MikrotikItem{"input.accept-unknown": "", "cluster-id": "0.0.0.0", "add-path-out": "none"},
			MikrotikItem{"cluster-id": "0.0.0.0", "add-path-out": "none"}},
		{"bgp 7.20", "7.20.8", "/routing/bgp/template",
			MikrotikItem{"cluster-id": "0.0.0.0", "router-id": "1.1.1.1", "input.ignore-as-path-len": "yes", "add-path-out": "none"},
			MikrotikItem{"add-path-out": "none"}},
		{"bgp 7.22 add-path-out not configured", "7.22", "/routing/bgp/connection",
			MikrotikItem{"add-path-out": "none", "name": "c"},
			MikrotikItem{"name": "c"}},
		{"ovpn server 7.16", "7.16.2", "/interface/ovpn-server/server",
			MikrotikItem{"enabled": "yes", "name": "s"},
			MikrotikItem{"enabled": "yes"}},
		{"ovpn server 7.17", "7.17", "/interface/ovpn-server/server",
			MikrotikItem{"enabled": "no", "name": "s"},
			MikrotikItem{"disabled": "yes", "name": "s"}},
	}
	original := RouterOSVersion
	defer func() { RouterOSVersion = original }()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RouterOSVersion = tt.version
			got := maps.Clone(tt.in)
			versionedWriteFields(got, tt.path, nil)
			if !maps.Equal(got, tt.want) {
				t.Errorf("versionedWriteFields() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestVersionedReadFields(t *testing.T) {
	tests := []struct {
		name    string
		version string
		path    string
		in      MikrotikItem
		want    MikrotikItem
	}{
		{"ssh before 7.21", "7.20.8", "/ip/ssh",
			MikrotikItem{"always-allow-password-login": "yes"},
			MikrotikItem{"always-allow-password-login": "yes"}},
		{"ssh 7.21 yes", "7.21.5", "/ip/ssh",
			MikrotikItem{"password-authentication": "yes"},
			MikrotikItem{"always-allow-password-login": "yes"}},
		{"ssh 7.25 yes-if-no-key", "7.25.3", "/ip/ssh",
			MikrotikItem{"password-authentication": "yes-if-no-key"},
			MikrotikItem{"always-allow-password-login": "no"}},
		{"ovpn server 7.16", "7.16.2", "/interface/ovpn-server/server",
			MikrotikItem{"enabled": "true"},
			MikrotikItem{"enabled": "true"}},
		{"ovpn server 7.25", "7.25.3", "/interface/ovpn-server/server",
			MikrotikItem{"disabled": "true", "name": "s"},
			MikrotikItem{"enabled": "no", "name": "s"}},
	}
	original := RouterOSVersion
	defer func() { RouterOSVersion = original }()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			RouterOSVersion = tt.version
			in := maps.Clone(tt.in)
			got := versionedReadFields(in, tt.path, nil)
			if !maps.Equal(got, tt.want) {
				t.Errorf("versionedReadFields() = %v, want %v", got, tt.want)
			}
			if !maps.Equal(in, tt.in) {
				t.Errorf("versionedReadFields() changed its input: %v", in)
			}
		})
	}
}
