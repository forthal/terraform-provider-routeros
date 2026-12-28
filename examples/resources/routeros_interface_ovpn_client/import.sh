terraform import routeros_interface_ovpn_client.office "name=ovpn-office"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/ovpn-client get [print show-ids]]
terraform import routeros_interface_ovpn_client.office "*1"
