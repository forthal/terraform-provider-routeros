terraform import routeros_interface_wireguard_peer.wg_peer "name=branch"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/wireguard/peers get [print show-ids]]
terraform import routeros_interface_wireguard_peer.wg_peer "*0"
