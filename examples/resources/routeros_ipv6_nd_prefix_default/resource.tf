resource "routeros_ipv6_nd_prefix_default" "default" {
  preferred_lifetime = "4h"
  valid_lifetime     = "1d"
}
