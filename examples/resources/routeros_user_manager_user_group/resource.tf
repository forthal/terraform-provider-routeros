resource "routeros_user_manager_attribute" "mikrotik_wireless_comment" {
  name       = "Mikrotik-Wireless-Comment"
  type_id    = 21
  value_type = "string"
}

resource "routeros_user_manager_attribute" "mikrotik_wireless_vlanid" {
  name       = "Mikrotik-Wireless-VLANID"
  type_id    = 26
  value_type = "uint32"
}

resource "routeros_user_manager_user_group" "test" {
  name = "test"
  attributes = [
    "${routeros_user_manager_attribute.mikrotik_wireless_comment.name}:Test Group",
    "${routeros_user_manager_attribute.mikrotik_wireless_vlanid.name}:100",
  ]
  inner_auths = [
    "ttls-chap",
    "ttls-pap",
  ]
  outer_auths = [
    "chap",
    "pap",
  ]
}

# RouterOS 7.26 and later: allowed_auth_methods and offered_eap_methods instead of inner_auths and outer_auths.
resource "routeros_user_manager_user_group" "eap" {
  name                 = "eap"
  allowed_auth_methods = ["eap-tls", "eap-peap-mschap2"]
  offered_eap_methods  = ["tls", "peap"]
}
