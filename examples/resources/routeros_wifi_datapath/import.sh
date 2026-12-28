terraform import routeros_wifi_datapath.datapath1 "name=datapath1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/wifi/datapath get [print show-ids]]
terraform import routeros_wifi_datapath.datapath1 "*1"
