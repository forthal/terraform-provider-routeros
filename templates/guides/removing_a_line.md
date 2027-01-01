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
| `~ vlan_filtering = true -> false`<br>`~ arp = "disabled" -> "enabled"` | It sets the attribute to what a new item has |
| `~ enabled = true -> false` | It turns the service off, and the plan warns. See [Services](#services) |
| `- ipsec_secret = (sensitive value) -> null` of a tunnel<br>`- use_ipsec = true -> null` of an L2TP client<br>`- password = (sensitive value) -> null` of a file sync | It turns the encryption off, and the plan warns. See [Tunnels](#tunnels) |
| `~ log = true -> false` | It turns the logging of a firewall rule off |
| `~ distance = 5 -> 1` | It sets the attribute to the default of the provider |
| `# forces replacement` | It deletes the object, and creates it again without the attribute, or with the default of the provider |
| An error | Nothing: RouterOS cannot clear the attribute. The error says what to do |
| `No changes` | Nothing: the router keeps the value. Set the attribute to what you want instead of removing it |

The description of an attribute says what happens without its line:

| The description says | Then |
|---|---|
| "Removing the line sets it back to …" | This value comes back, of a new item or of the provider |
| "Removing the line gives an error in the plan", for some only "while" another attribute has a certain value | Nothing changes on the router |
| "Removing the line deletes the object and creates it again without the attribute.", or "with" the default of the provider | The plan replaces the resource |
| "Removing the line turns … off, and the plan warns." | See [Services](#services) and [Tunnels](#tunnels) |
| "Removing the line changes nothing on the router." | The plan says `No changes` |
| Nothing about it | The attribute goes back to what means none: no value, `no`, `false` or `0` |

The attributes in a nested block have no such sentence. Many attributes still have the one
about `No changes`, `disabled` among them: nobody has measured yet what brings back the
state of a new item, or the resource has not moved to the new rule. The releases to come
move more of them, and their release notes say which.

What you never had in the configuration stays on the router as it is, with the
exceptions in
[Attributes you leave out or remove](../index.md#attributes-you-leave-out-or-remove):
defaults of the provider, nested blocks, `blackhole` of a route, `inner_auths`
and `outer_auths` of a User Manager group, and the
[first apply after an import](../index.md#the-first-apply-after-an-import-or-an-update-of-the-provider).

For some attributes the provider has to know that the line was there. It writes
that down with each apply that changes the resource, since release 2.24. If nobody
has changed the resource since the update of the provider, or since an import, the
plan shows no change for them. So write the value that you want in such a resource
instead of removing the line. A yes or no that somebody has switched on the router
since the last apply stays, too. So does the value of an attribute in
`ignore_changes` that the provider has never written.

~> **Did you remove such a line with release 2.24?** That release wrote down that the
line was there, and still said `No changes` when it was gone. So the first plan
after the update sets the attribute back, although you changed nothing since. Read
that plan before you apply it. Where the value has to stay, put the line back. But if an
apply of 2.24 has changed the resource after the line was gone, the plan shows nothing and
the value stays: write the value that you want.

If an apply ends with an error, maybe the router has taken the change, and only its answer
is missing. The next refresh sees that, except for a secret: write that line again, or the
value that you want, before you remove it.

RouterOS can refuse the value of a new item, too, and then the apply ends with its error:
`mtu` of `routeros_interface_macvlan` goes back to 1500, which is too much for an
interface with a smaller MTU. Write a value that fits.

After a router has gone back to an older release of RouterOS, the plan does not set back
what this release does not have. Once the router is on the newer release again, the next
plan sets it back.

## Lines that protect

These lines protect the router or its clients, and a new item does not have them. When
one goes, the router can let more in, or through, than before. Look for them in the plan,
above all in the first one after the update to release 3.0.0. A line with a value in the
table protects only with that value. One without protects with any other than the value of
a new item. The page of the resource names that value, and where it says nothing, the value
is none, `no`, `false` or `0`.

| Resource | Lines |
|---|---|
| `routeros_bridge`<br>`routeros_interface_bridge` | `arp = "disabled"`, `arp = "reply-only"`, `dhcpv6_snooping = true`, `fast_forward = false`, `igmp_snooping = true`, `ra_guard = true`, `vlan_filtering = true` |
| `routeros_bridge_port`<br>`routeros_interface_bridge_port` | `bpdu_guard = true`, `broadcast_flood = false`, `frame_types`, `hw = false`, `learn = "no"`, `mvrp_registrar_state = "fixed"`, `pvid`, `restricted_role = true`, `restricted_tcn = true`, `tag_stacking = true`, `unknown_multicast_flood = false`, `unknown_unicast_flood = false` |
| `routeros_container_mounts` | `mode` |
| `routeros_gre`<br>`routeros_interface_gre`<br>`routeros_interface_ipip`<br>`routeros_ipip` | `allow_fast_path = false`, `ipsec_secret` |
| `routeros_interface_6to4`<br>`routeros_interface_gre6` | `ipsec_secret` |
| `routeros_interface_eoip` | `allow_fast_path = false`, `arp = "disabled"`, `arp = "reply-only"`, `ipsec_secret` |
| `routeros_interface_macvlan`<br>`routeros_interface_vlan`<br>`routeros_vlan` | `arp = "disabled"`, `arp = "reply-only"` |
| `routeros_interface_vxlan` | `allow_fast_path = false`, `arp = "disabled"`, `arp = "reply-only"`, `hw = false`, `learning = false` |
| `routeros_ip_firewall_connection_tracking` | `loose_tcp_tracking = false` |
| `routeros_ip_neighbor_discovery_settings` | `discover_interface_list`, `mode`, `protocol` |
| `routeros_ip_settings` | `ip_forward = false`, `rp_filter`, `tcp_syncookies = true` |
| `routeros_ipv6_settings` | `accept_redirects = "no"`, `accept_router_advertisements = "no"`, `accept_router_advertisements_on`, `disable_link_local_address = true`, `forward = false` |
| `routeros_tool_netwatch` | `check_certificate = true` |

One value is an exception: `discover_interface_list = "all"` does not protect, as more
neighbors see the router with it than with the `static` of a new item.

Of these, the plan warns only for `ipsec_secret`. See [Tunnels](#tunnels).

Not in the table are:

- `enabled = true` of a service: see [Services](#services).
- Lines that the plan has always shown as removed. Many of them protect, too, such as the
  matchers of a firewall rule, `dhcp_snooping` of `routeros_interface_bridge` and
  `disable_ipv6` of `routeros_ipv6_settings`.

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

## Tunnels

Without the line `ipsec_secret`, the apply takes the secret off the router. **The
tunnel stays up and goes on without encryption**, unless an IPsec policy of your own
covers it. The plan warns:

```
Warning: The GRE tunnel branch of router.example loses its encryption: ipsec_secret was removed from this routeros_interface_gre
```

The same goes for `ipsec_secret = ""`, as from a variable that is empty. The plan shows both
in the same way, and the warning then says `ipsec_secret is empty in this …`. For a value
that is known only in the apply, the warning comes during the apply.

This is so for `routeros_interface_6to4`, `routeros_interface_eoip`,
`routeros_interface_eoipv6`, `routeros_interface_gre`, `routeros_interface_gre6` and
`routeros_interface_ipip`. Safe Mode does not undo it. To keep the tunnel encrypted, put
the line back. For a tainted tunnel the same happens, but without the warning.

`routeros_interface_ipipv6` is different: without the line the router keeps the secret, and
the plan says `No changes`. `ipsec_secret = ""` turns its encryption off, and the plan
warns. A tunnel that is replaced without the line, as with `-replace` or a tainted one, has no
secret after that either, and there is no warning.

RouterOS encrypts `routeros_interface_eoip`, `routeros_interface_gre` and
`routeros_interface_ipip` only with `allow_fast_path = false`. If you remove that line and
keep `ipsec_secret`, the plan is an error and nothing changes.

If you removed `allow_fast_path = false` with release 2.24, the first plan after the update
is that error, although you changed nothing since. Put the line back.

Two more lines turn encryption on, and the plan warns in the same way when they go:

- `use_ipsec = true` of `routeros_interface_l2tp_client`. The apply turns IPsec off. If the
  server takes that, the tunnel goes on with only the encryption of its PPP profile, or
  with none.
- `password` of `routeros_file_sync`, also when it is `""`. RouterOS encrypts a sync only
  with a password.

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
