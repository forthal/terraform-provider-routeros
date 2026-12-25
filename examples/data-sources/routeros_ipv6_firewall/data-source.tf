data "routeros_ipv6_firewall" "fw" {
  rules {
    filter = {
      chain = "input"
    }
  }

  mangle {
    match {
      property = "action"
      values   = ["mark-connection", "mark-packet"]
    }
  }

  nat {}
}

output "marks" {
  value = [for rule in data.routeros_ipv6_firewall.fw.mangle : [rule.id, rule.comment]]
}
