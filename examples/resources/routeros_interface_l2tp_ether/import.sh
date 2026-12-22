#The ID can be found via API or the terminal
#The command for the terminal is -> /interface/l2tp-ether/print show-ids
terraform import routeros_interface_l2tp_ether.site_b "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_interface_l2tp_ether.site_b "name=l2tp-ether-site-b"
