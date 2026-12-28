# The VRFs that somebody has added: main is always there.
data "routeros_ip_vrfs" "own" {
  filter = { builtin = false }
}
