package routeros

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// services are the menus whose enabled runs a service that is off on a new router
// (TestAccNewServicesAreOff), or in a new entry of /interface/ovpn-server/server
// (TestAccNewOpenVPNServerIsOff). An
// enabled = true that is removed from the configuration turns it off, and the plan warns
// (ADR-0003, decision 8). The value is what the warning calls it.
//
// /tool/bandwidth-server and /tool/mac-server/ping are not here: they are on in a new
// router, so their enabled stays as it is. Nor is /interface/wireless/cap, which a router
// without a wireless interface does not turn on: nobody has measured what turns it off.
var services = map[string]string{
	"/caps-man/manager":             "the CAPsMAN of the wireless package",
	"/file/rsync-daemon":            "the rsync daemon",
	"/interface/l2tp-server/server": "the L2TP server",
	"/interface/ovpn-server/server": "the OpenVPN server",
	"/interface/pptp-server/server": "the PPTP server",
	"/interface/sstp-server/server": "the SSTP server",
	"/interface/wifi/cap":           "the CAP",
	"/interface/wifi/capsman":       "CAPsMAN",
	"/ip/nat-pmp":                   "NAT-PMP",
	"/ip/proxy":                     "the web proxy",
	"/ip/socks":                     "the SOCKS server",
	"/ip/traffic-flow":              "Traffic Flow",
	"/ip/upnp":                      "UPnP",
	"/snmp":                         "SNMP",
	"/system/ntp/client":            "the NTP client",
	"/system/ntp/server":            "the NTP server",
	"/tool/romon":                   "RoMON",
	"/tr069-client":                 "the TR-069 client",
	"/user-manager":                 "User Manager",
}

// serviceOf returns what the warning calls the service of a resource, or "".
func serviceOf(s map[string]*schema.Schema) string {
	path, _ := s[MetaResourcePath].Default.(string)
	return services[path]
}

// serviceOffWarning is for a plan that turns a service off because its line was removed. Terraform
// adds the address of the resource. It shows only one of several warnings with the same summary,
// so that has the router, and the name where a router has several.
func (r leftOutResource) serviceOffWarning(typeName, router string, prior, config, planned cty.Value, record bool) []*tfprotov5.Diagnostic {
	service := serviceOf(r.schema)
	if service == "" || !config.GetAttr(KeyEnabled).IsNull() || !isOn(prior, KeyEnabled) || isOn(planned, KeyEnabled) {
		return nil
	}
	if !record && slices.Contains(r.names, KeyEnabled) {
		return nil // Maybe it never was in the configuration: the warning of the first apply names it.
	}
	which := strings.ToUpper(service[:1]) + service[1:]
	if _, ok := r.schema[KeyName]; ok && !prior.GetAttr(KeyName).IsNull() {
		which += " " + prior.GetAttr(KeyName).AsString()
	}
	if router != "" {
		which += " of " + router
	}
	return []*tfprotov5.Diagnostic{{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  fmt.Sprintf("%s goes off: enabled was removed from this %s", which, typeName),
		Detail: fmt.Sprintf("The line enabled = true is not in the configuration any more, so the apply turns %s off, for everybody who uses it. "+
			"To keep it on, put this line back into the resource:\n  enabled = true\n\n"+
			"Safe Mode (safe_mode = true of the provider) undoes that only if the provider itself cannot log in right after it.", service),
	}}
}

// routerHost is the host of the router that a client talks to, for a message: with the port
// where that is not the usual one, and never with a login. "" while nobody knows it.
func routerHost(client any) string {
	address := ""
	switch c := client.(type) {
	case wrappedClient:
		return routerHost(c.under())
	case *safeModeClient:
		return routerHost(c.ApiClient)
	case *ApiClient:
		address = c.HostURL
	case *RestClient:
		if u, err := url.Parse(c.HostURL); err == nil {
			address = u.Host
		}
	}
	if host, port, err := net.SplitHostPort(address); err == nil && slices.Contains([]string{"80", "443", "8728", "8729"}, port) {
		return host
	}
	return address
}

// describeServices adds to the documentation of the services what a removed line does.
func describeServices(resources map[string]*schema.Resource) {
	for _, r := range resources {
		service := serviceOf(r.Schema)
		if service == "" {
			continue
		}
		when := ". The plan shows it and warns."
		if slices.Contains(hiddenWhenLeftOut(r.Schema), KeyEnabled) {
			when = ", if an apply of release 2.24 or later has created or changed the resource with this line in it. The plan shows it and warns. " +
				"Otherwise the plan shows nothing and the service stays on: write `enabled = false` to turn it off."
		}
		r.Description = strings.TrimSpace(r.Description + "\n\n" + fmt.Sprintf("~> **Removing the line `enabled = true` turns %s off**%s "+
			"For a change on a router that is far away, set [`safe_mode = true`](../index.md#safe-mode) in the provider, which needs `api://` or `apis://`. "+
			"It undoes the change only if the provider itself cannot log in right after it, as when Terraform comes through a VPN that goes off. "+
			"It does not help others who use the service, so read the plan. See [Removing a line](../guides/removing_a_line.md).", service, when))
	}
}
