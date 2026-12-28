terraform import routeros_zerotier_interface.zerotier1 "name=zerotier1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/zerotier/interface get [print show-ids]]
terraform import routeros_zerotier_interface.zerotier1 "*1"
