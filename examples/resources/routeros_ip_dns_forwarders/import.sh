terraform import routeros_ip_dns_forwarders.test "name=test"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/dns/forwarders get [print show-ids]]
terraform import routeros_ip_dns_forwarders.test "*1"
