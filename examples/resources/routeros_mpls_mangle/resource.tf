resource "routeros_mpls_mangle" "voice" {
  chain    = ["forward"]
  exp      = ["5"]
  set_mark = "voice"
}

resource "routeros_mpls_mangle" "bulk" {
  chain   = ["forward"]
  exp     = ["1", "2"]
  set_exp = "0"
}
