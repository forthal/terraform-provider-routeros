terraform import 'routeros_ip_service.tls["www-ssl"]' "name=www-ssl"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/service get [print show-ids]]
terraform import 'routeros_ip_service.tls["www-ssl"]' "*6"
# Warning: set `address` in the configuration to the list the router has
# (`available-from` on RouterOS 7.24+). Without it, the next apply sends an
# empty list and the service accepts connections from any address.
