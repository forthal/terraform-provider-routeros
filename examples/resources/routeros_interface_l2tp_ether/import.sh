terraform import routeros_interface_l2tp_ether.site_b "name=l2tp-ether-site-b"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/l2tp-ether get [print show-ids]]
terraform import routeros_interface_l2tp_ether.site_b "*1"
