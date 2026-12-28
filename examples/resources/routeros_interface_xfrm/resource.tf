variable "ipsec_secret" {
  type      = string
  sensitive = true
}

resource "routeros_interface_xfrm" "branch" {
  name = "xfrm-branch"
  mtu  = 1400
}

# The policies of this group encrypt what goes into the interface.
resource "routeros_ip_ipsec_policy_group" "branch" {
  name      = "branch"
  interface = routeros_interface_xfrm.branch.name
}

resource "routeros_ip_ipsec_peer" "branch" {
  name          = "branch"
  address       = "203.0.113.2/32"
  exchange_mode = "ike2"
}

resource "routeros_ip_ipsec_identity" "branch" {
  peer                  = routeros_ip_ipsec_peer.branch.name
  auth_method           = "pre-shared-key"
  secret                = var.ipsec_secret
  generate_policy       = "port-strict"
  policy_template_group = routeros_ip_ipsec_policy_group.branch.name
}

resource "routeros_ip_ipsec_policy" "branch" {
  peer        = routeros_ip_ipsec_peer.branch.name
  group       = routeros_ip_ipsec_policy_group.branch.name
  tunnel      = true
  src_address = "192.168.51.0/24"
  dst_address = "192.168.52.0/24"

  # Another mtu replaces the interface, and so does turning it on. RouterOS can refuse that while the policy works on it.
  lifecycle {
    replace_triggered_by = [routeros_interface_xfrm.branch.id]
  }
}

# The network at the other end is behind the interface.
resource "routeros_ip_route" "branch" {
  dst_address = "192.168.52.0/24"
  gateway     = routeros_interface_xfrm.branch.name
}
