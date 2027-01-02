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
| `~ disabled = true -> false` | **It turns the item on**, such as a firewall rule or a user, and the plan warns. See [Items that go on](#items-that-go-on) |
| `~ disabled = false -> true` | **It turns the item off**, such as a PPPoE client, and the plan warns. See [Items that go off](#items-that-go-off) |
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
| "Removing the line `disabled = true` turns it on, and the plan warns." | See [Items that go on](#items-that-go-on) |
| "Removing the line `disabled = false` turns it off, and the plan warns." | See [Items that go off](#items-that-go-off) |
| "Removing the line turns … off, and the plan warns." | See [Services](#services) and [Tunnels](#tunnels) |
| "Removing the line changes nothing on the router." | The plan says `No changes` |
| Nothing about it | The attribute goes back to what means none: no value, `no`, `false` or `0` |

The attributes in a nested block have no such sentence. Many attributes still have the one
about `No changes`: nobody has measured yet what brings back the state of a new item, or
the resource has not moved to the new rule. The releases to come move more of them, and
their release notes say which.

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
after the update sets the attribute back, although you changed nothing since. **With
`disabled = true`, that turns the item on. With `disabled = false`, it turns
[some items](#items-that-go-off) off**, such as a PPPoE client. Read that plan before you
apply it. Where the value has to stay, put the line back. But if an apply of 2.24 has
changed the resource after the line was gone, the plan shows nothing and the value stays:
write the value that you want.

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

Of the lines in the table, the plan warns only for `ipsec_secret`. See [Tunnels](#tunnels).

Not in the table are:

- `enabled = true` of a service: see [Services](#services).
- `disabled = true` of an item: see [Items that go on](#items-that-go-on).
- Lines that the plan has always shown as removed. Many of them protect, too, such as the
  matchers of a firewall rule, `dhcp_snooping` of `routeros_interface_bridge` and
  `disable_ipv6` of `routeros_ipv6_settings`.

## Items that go on

A new item is on. So without the line `disabled = true`, the apply turns the item on:

```
  ~ resource "routeros_ip_firewall_filter" "support" {
      ~ disabled = true -> false
        id       = "*3"
        # (4 unchanged attributes hidden)
    }

Plan: 0 to add, 1 to change, 0 to destroy.

Warning: The filter rule "remote support" (*3) of router.example goes on: disabled was removed from this routeros_ip_firewall_filter
```

**That can let somebody in**: a firewall rule that accepts, a user of the router, a PPP
account, a VPN peer, a tunnel or a wireless network works again. The warning names each
item, and says what it means that it goes on. It shows the `name` or the `comment`, also
when that comes from a sensitive variable. To keep the item off, keep its line:

```terraform
resource "routeros_ip_firewall_filter" "support" {
  chain    = "input"
  action   = "accept"
  comment  = "remote support"
  disabled = true
}
```

It is so only for a line that was there:

| The item is off on the router, and | Without a line for `disabled` |
|---|---|
| an apply of release 2.24 or later has created or changed the resource with `disabled = true` in it | The plan turns it on, and warns |
| you removed the line while you used release 2.24, and no apply has changed the resource since | **The first plan after the update turns it on**, and warns, although you changed nothing since |
| somebody has turned it off by hand, or you have imported it, or the last apply was with a release before 2.24 | It stays off, and the plan shows no change |
| `disabled` is in `ignore_changes` | It stays off, unless the plan replaces the resource: then **the new item is on, and no plan warns** |
| RouterOS made the item itself: `default`, `builtin`, `dynamic` or `default_name` in the state says so | It stays off. That is so for an entry of an address list with a `timeout`, too: RouterOS marks it as `dynamic`, whoever added it. RouterOS does not mark all of its items, such as the user `admin`: see below |
| the plan replaces the resource | The new item is on, and the plan warns, also if the line never was there. It does not warn for a tainted resource, for `disabled` in `ignore_changes`, and with `-replace` if no line was there or `disabled` is known only in the apply. For the [items that stay as they are](#items-that-stay-as-they-are) it never warns, and the new item is what RouterOS makes of it |

So keep `disabled = true` in the resource of an item that has to stay off, also next to
`ignore_changes`. To turn an item on in any case, write `disabled = false`, and the plan has
no warning.

~> **Have you turned the user `admin` off,** as guides for a secure router recommend? Keep
`disabled = true` in its `routeros_system_user`. Without the line, somebody can log in with
this account and its password again.

### Items that go off

**In some menus a new item is off.** There a removed `disabled = false` turns the item off,
with a warning, too, and a removed `disabled = true` changes nothing. Here, too, **a line
that you removed while you used release 2.24 takes effect in the first plan after the
update**. To keep the item on, put `disabled = false` back. Write it also where the line
never was, or next to `ignore_changes`: if a plan replaces the resource, the new item is off
without it, and in the cases above no plan warns.

| Resource | What goes off |
|---|---|
| `routeros_interface_l2tp_client`<br>`routeros_interface_pppoe_client`<br>`routeros_interface_pptp_client`<br>`routeros_interface_sstp_client` | The connection. **If the router reaches the internet through it, or Terraform the router, that is gone** |
| `routeros_interface_l2tp_ether` | The tunnel |
| `routeros_ip_hotspot` | The login. **The network is open then: nobody in it has to log in any more** |
| `routeros_pppoe_server` | The server, for everybody who uses it |
| `routeros_ip_dhcp_relay`<br>`routeros_ip_dhcp_server_alert`<br>`routeros_ip_socksify` | The relay, the alert or the service |
| `routeros_capsman_manager_interface` | The entry, so that other entries decide about this interface |
| `routeros_app` | The app, with its containers |

### Items that stay as they are

**These items stay as they are** when the line goes, and the plan shows no change. RouterOS
makes them itself, or nobody has measured yet what a new one has. Write the value that you
want:

| Resource | Why |
|---|---|
| `routeros_interface_ethernet`<br>`routeros_interface_lte`<br>`routeros_interface_w60g`<br>`routeros_ip_firewall_service_port`<br>`routeros_ip_hotspot_service_port`<br>`routeros_ip_service` | RouterOS makes them |
| `routeros_interface_ethernet_switch_crs_egress_vlan_tag`<br>`routeros_interface_ethernet_switch_crs_egress_vlan_translation`<br>`routeros_interface_ethernet_switch_crs_ingress_vlan_translation`<br>`routeros_interface_ethernet_switch_crs_vlan`<br>`routeros_interface_ethernet_switch_rule`<br>`routeros_interface_ethernet_switch_vlan`<br>`routeros_interface_w60g_station`<br>`routeros_interface_wireless`<br>`routeros_interface_wireless_connect_list`<br>`routeros_system_led`<br>`routeros_wifi`<br>`routeros_zerotier`<br>`routeros_zerotier_interface` | Not measured: they take hardware that the routers of the tests do not have, or an account |

### More about these items

- **If `disabled` comes from a value that is known only in the apply**, and turns out to be
  `null`, the warning comes during the apply, and not in the plan. The plan then says
  `disabled = true -> (known after apply)`. If that plan replaces the resource, it warns
  that the item can go on, and the apply says nothing.
- **A rule that goes on is judged as one that is on.** The plan or the apply of a rule in a
  chain that `routeros_routing_settings` uses is an error if the chain would refuse every
  route after that.
- **`routeros_interface_xfrm` is replaced** to go on, as its page says.

Safe Mode undoes it only if the provider itself cannot log in right after it, as when a
rule that drops goes on, or the PPPoE client goes off that Terraform reaches the router
through. So use it for such an apply: it takes a `hosturl` of `api://` or `apis://`. It does
not see that somebody else can come in now, or that the router has lost the internet. See
[What Safe Mode covers](#what-safe-mode-covers).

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

| You remove the line for `disabled`, and | With `safe_mode` |
|---|---|
| a client goes off that Terraform reaches the router through | The router turns it on again, and the apply fails with an error |
| a client goes off that the router reaches the internet through, and Terraform is in the local network | **It goes off and stays off**, and the apply succeeds |
| a rule goes on that drops the connection of the provider | The router turns the rule off again, and the apply fails with an error |
| a rule, a user or a tunnel goes on that lets somebody in | **It is on and stays on**, and the apply succeeds |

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
