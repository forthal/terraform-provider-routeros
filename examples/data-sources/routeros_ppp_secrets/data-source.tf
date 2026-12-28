# Who may use the L2TP server.
data "routeros_ppp_secrets" "l2tp" {
  filter = { disabled = false }

  match {
    property = "service"
    values   = ["l2tp", "any"]
  }
}

output "names" {
  value = data.routeros_ppp_secrets.l2tp.secrets[*].name
}
