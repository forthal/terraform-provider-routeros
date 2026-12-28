resource "routeros_interface_l2tp_server_binding" "branch" {
  name = "l2tp-branch"
  user = "branch"
}
