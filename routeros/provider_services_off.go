package routeros

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// services are the menus of settings whose enabled runs a service that is off on a new
// router. An enabled = true that is removed from the configuration turns it off, and the
// plan warns (ADR-0003, decision 8). The value is what the warning calls it.
//
// /tool/bandwidth-server and /tool/mac-server/ping are not here: they are on in a new
// router, so their enabled stays as it is. Nor is /interface/wireless/cap, which a router
// without a wireless interface does not turn on: nobody has measured what turns it off.
var services = map[string]string{
	"/caps-man/manager":             "the CAPsMAN of the wireless package",
	"/interface/l2tp-server/server": "the L2TP server",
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
	"/user-manager":                 "User Manager",
}

// serviceOf returns what the warning calls the service of a resource, or "".
func serviceOf(s map[string]*schema.Schema) string {
	path, _ := s[MetaResourcePath].Default.(string)
	return services[path]
}

// serviceOffWarning is for a plan that turns a service off because its line was removed. The
// address of the resource comes from Terraform, which adds it for the attribute.
func (r leftOutResource) serviceOffWarning(typeName string, prior, config, planned cty.Value, record bool) []*tfprotov5.Diagnostic {
	service := serviceOf(r.schema)
	if service == "" || !config.GetAttr(KeyEnabled).IsNull() || !isOn(prior, KeyEnabled) || isOn(planned, KeyEnabled) {
		return nil
	}
	if !record && slices.Contains(r.names, KeyEnabled) {
		return nil // Maybe it never was in the configuration: the warning of the first apply names it.
	}
	return []*tfprotov5.Diagnostic{{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  fmt.Sprintf("%s goes off: enabled was removed from this %s", strings.ToUpper(service[:1])+service[1:], typeName),
		Detail: fmt.Sprintf("The line enabled = true is not in the configuration any more, so the apply turns %s off, for everybody who uses it. "+
			"To keep it on, put this line back into the resource:\n  enabled = true\n\n"+
			"Safe Mode (safe_mode = true of the provider) undoes that only if the provider itself cannot log in right after it.", service),
		Attribute: tftypes.NewAttributePath().WithAttributeName(KeyEnabled),
	}}
}

// describeServices adds to the documentation of the services what a removed line does.
func describeServices(resources map[string]*schema.Resource) {
	for _, r := range resources {
		service := serviceOf(r.Schema)
		if service == "" {
			continue
		}
		r.Description = strings.TrimSpace(r.Description + "\n\n" + fmt.Sprintf("~> **Removing the line `enabled = true` turns %s off.** "+
			"The plan shows it and warns. [Safe Mode](../index.md#safe-mode) undoes it only if the provider itself cannot log in right after it, "+
			"as when Terraform comes through a VPN that goes off. It does not help others who use the service, so read the plan. "+
			"See [Removing a line](../guides/removing_a_line.md).", service))
	}
}
