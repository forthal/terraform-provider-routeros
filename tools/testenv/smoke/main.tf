# Smoke test configuration for `testenv smoke` (smoke.go): a small but typical
# router setup, applied with the provider built from this checkout. The
# connection comes from ROS_HOSTURL, ROS_USERNAME, ROS_PASSWORD, ROS_INSECURE.

terraform {
  required_providers {
    routeros = {
      source = "terraform-routeros/routeros"
    }
  }
}

provider "routeros" {}

variable "transport" {
  description = "Set by the smoke test: the provider runs once over REST and once over the API."
  type        = string
}

locals {
  prefix = "smoke-${var.transport}"
  vlan   = var.transport == "api" ? 110 : 120
  net    = var.transport == "api" ? "10.110.0" : "10.120.0"
}

data "routeros_system_resource" "router" {}

resource "routeros_interface_bridge" "lan" {
  name           = "${local.prefix}-br"
  vlan_filtering = true
}

resource "routeros_interface_vlan" "lan" {
  name      = "${local.prefix}-vlan"
  interface = routeros_interface_bridge.lan.name
  vlan_id   = local.vlan
}

resource "routeros_interface_list" "lan" {
  name = "${local.prefix}-list"
}

resource "routeros_interface_list_member" "lan" {
  list      = routeros_interface_list.lan.name
  interface = routeros_interface_vlan.lan.name
}

resource "routeros_ip_address" "lan" {
  address   = "${local.net}.1/24"
  interface = routeros_interface_vlan.lan.name
}

resource "routeros_ip_pool" "lan" {
  name   = "${local.prefix}-pool"
  ranges = ["${local.net}.100-${local.net}.199"]
}

resource "routeros_ip_dhcp_server_network" "lan" {
  address    = "${local.net}.0/24"
  gateway    = "${local.net}.1"
  dns_server = ["${local.net}.1"]
}

resource "routeros_ip_dhcp_server" "lan" {
  name         = "${local.prefix}-dhcp"
  interface    = routeros_interface_vlan.lan.name
  address_pool = routeros_ip_pool.lan.name
  lease_time   = "1h"
}

resource "routeros_ip_dns_record" "router" {
  name    = "${local.prefix}.lan"
  address = "${local.net}.1"
  type    = "A"
}

resource "routeros_ip_firewall_addr_list" "trusted" {
  list    = "${local.prefix}-trusted"
  address = "${local.net}.0/24"
}

resource "routeros_ip_firewall_filter" "accept_trusted" {
  chain            = "input"
  action           = "accept"
  src_address_list = routeros_ip_firewall_addr_list.trusted.list
  comment          = "${local.prefix} accept trusted"
}

resource "routeros_ip_firewall_nat" "masquerade" {
  chain              = "srcnat"
  action             = "masquerade"
  out_interface_list = routeros_interface_list.lan.name
  comment            = "${local.prefix} masquerade"
}

resource "routeros_ip_route" "remote" {
  dst_address = "192.168.${local.vlan}.0/24"
  gateway     = "${local.net}.254"
  comment     = "${local.prefix} remote site"
  depends_on  = [routeros_ip_address.lan]
}

resource "routeros_system_script" "hello" {
  name   = "${local.prefix}-hello"
  source = ":log info \"hello from ${local.prefix}\""
}

resource "routeros_system_scheduler" "hello" {
  name     = "${local.prefix}-hello"
  on_event = routeros_system_script.hello.name
  interval = "1d"
}

output "routeros_version" {
  value = data.routeros_system_resource.router.version
}
