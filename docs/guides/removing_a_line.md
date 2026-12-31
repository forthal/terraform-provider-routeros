---
page_title: "Removing a line from a resource"
subcategory: ""
---

# Removing a line from a resource

What happens on the router when you remove an attribute from a resource, and
the resource stays? The plan tells. There are three kinds of attributes:

| The plan shows | What the apply does |
|---|---|
| `- comment = "lan" -> null` | It clears the attribute: the router has what a new item has. If RouterOS cannot clear it, the plan is an error instead, and says what to do |
| `~ enabled = true -> false` | It turns the service off, and the plan warns. See [Services](#services) |
| `No changes` | Nothing: the router keeps the value. Set the attribute to what you want instead of removing it |

The third kind is still the most common one, `disabled` among them. The releases
to come move more attributes to the first two, and their release notes say which.

What you never had in the configuration stays on the router as it is. The
exception is the
[first apply after an import](../index.md#the-first-apply-after-an-import-or-an-update-of-the-provider).

## Services

Without the line `enabled = true`, the apply turns the service off (the web proxy
and the SOCKS server show `true -> null`):

```
  ~ resource "routeros_interface_l2tp_server" "vpn" {
      ~ enabled = true -> false
        id      = "interface.l2tp-server.server"
        # (1 unchanged attribute hidden)
    }

Plan: 0 to add, 1 to change, 0 to destroy.

Warning: The L2TP server goes off: enabled was removed from this routeros_interface_l2tp_server
```

The provider has to know that the line was there. It writes that down with each
apply that changes the resource, since release 2.24. If nobody has changed the
resource since the update of the provider, or since an import, the plan shows no
change, and the service stays on. To turn it off in any case, write
`enabled = false`.

A service that somebody has turned on by hand stays on, if the configuration
does not have `enabled`. The bandwidth test server and the MAC ping server stay
on, too: a new router has them on. So does the CAP of the wireless package
(`routeros_interface_wireless_cap`), for which nobody has measured it yet.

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
