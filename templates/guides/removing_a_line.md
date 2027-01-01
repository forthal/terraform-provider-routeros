---
page_title: "Removing a line from a resource"
subcategory: ""
---

# Removing a line from a resource

What happens on the router when you remove an attribute from a resource, and
the resource stays? The plan tells:

| The plan shows | What the apply does |
|---|---|
| `- comment = "lan" -> null` | It clears the attribute: the router has what a new item has |
| `~ enabled = true -> false` | It turns the service off, and the plan warns. See [Services](#services) |
| `~ log = true -> false` | It turns the logging of a firewall rule off |
| `~ distance = 5 -> 1` | It sets the attribute to the default of the provider |
| `# forces replacement` | It deletes the object, and creates it again without the attribute |
| An error | Nothing: RouterOS cannot clear the attribute. The error says what to do |
| `No changes` | Nothing: the router keeps the value. Set the attribute to what you want instead of removing it |

`No changes` is still the most common one, `disabled` among them. The releases
to come move more attributes to the others, and their release notes say which.

What you never had in the configuration stays on the router as it is, with the
exceptions in
[Attributes you leave out or remove](../index.md#attributes-you-leave-out-or-remove):
defaults of the provider, nested blocks, `blackhole` of a route, `inner_auths`
and `outer_auths` of a User Manager group, and the
[first apply after an import](../index.md#the-first-apply-after-an-import-or-an-update-of-the-provider).

## Services

Without the line `enabled = true`, the apply turns the service off:

```
  ~ resource "routeros_interface_l2tp_server" "vpn" {
      ~ enabled = true -> false
        id      = "interface.l2tp-server.server"
        # (1 unchanged attribute hidden)
    }

Plan: 0 to add, 1 to change, 0 to destroy.

Warning: The L2TP server of router.example goes off: enabled was removed from this routeros_interface_l2tp_server
```

These services go off:

| Resource | When |
|---|---|
| `routeros_capsman_manager`<br>`routeros_interface_l2tp_server`<br>`routeros_interface_sstp_server`<br>`routeros_ip_nat_pmp`<br>`routeros_ip_traffic_flow`<br>`routeros_ip_upnp`<br>`routeros_ovpn_server`<br>`routeros_snmp`<br>`routeros_system_ntp_client`<br>`routeros_system_ntp_server`<br>`routeros_tool_romon`<br>`routeros_user_manager_settings`<br>`routeros_wifi_cap`<br>`routeros_wifi_capsman` | If an apply of release 2.24 or later has created or changed the resource with this line in it. The provider writes that down then. Otherwise, as after an import or an update from an older release, the plan shows no change and the service stays on. One that somebody has turned on by hand stays on, too |
| `routeros_file_rsync_daemon`<br>`routeros_interface_pptp_server`<br>`routeros_ip_proxy`<br>`routeros_ip_socks`<br>`routeros_tr069_client` | Always: the plan shows `enabled = true -> null`. The first apply after an import turns off also one that never had the line, with a warning of its own |

To turn a service off in any case, write `enabled = false`.

~> **Did you remove the line with release 2.24?** That release wrote down that the
line was there, and still said `No changes` when it was gone. So the first plan
after the update turns the service off, and warns, although you changed nothing
since. Read that plan before you apply it. Where the service has to stay on, put
`enabled = true` back. But if an apply of 2.24 has changed the resource after the
line was gone, the plan shows nothing and the service stays on: write
`enabled = false` to turn it off.

These stay on when the line goes, and the plan shows no change:

| Resource | Why |
|---|---|
| `routeros_tool_bandwidth_server`<br>`routeros_tool_mac_server_ping` | A new router has them on |
| `routeros_interface_wireless_cap` | Nobody has measured it yet: it takes a wireless interface |

- **If `enabled` comes from a value that is known only in the apply**, and turns
  out to be `null`, the warning comes during the apply, and not in the plan.
- **Terraform shows only one of several warnings with the same first line.** That
  line has the address of the router, so one module for several routers warns for
  each of them. The address is missing if it is not known in the plan. The
  `~ enabled` lines of the plan always have every resource.
- **If the plan replaces the resource at the same time**, as with `-replace`, the
  service stays on in spite of the warning, except `routeros_ip_proxy` and
  `routeros_ip_socks`. Write `enabled = false` then. For a tainted resource the
  same happens, but without the warning.

To keep a service on that the plan turns off, put the line back:

```terraform
resource "routeros_interface_l2tp_server" "vpn" {
  enabled = true
}
```

## What Safe Mode covers

With [`safe_mode`](../index.md#safe-mode), the provider undoes a change if it
cannot log in to the router again right after it. That is all it looks at:

| You remove `enabled = true` of a VPN server, and | With `safe_mode` |
|---|---|
| Terraform reaches the router through this VPN | The router undoes the change, and the apply fails with an error |
| Terraform comes from the local network, and others use the VPN | **The VPN goes off and stays off**, and the apply succeeds |

So turn it on for a change of a service, a tunnel or the firewall of a router
that is far away:

```terraform
provider "routeros" {
  hosturl   = "apis://router.example"
  safe_mode = true
}
```

It is no replacement for reading the plan. It does not see that somebody else
is cut off, nor that a change lets somebody in.
