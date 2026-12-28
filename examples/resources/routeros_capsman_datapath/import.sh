terraform import routeros_capsman_datapath.test_datapath "name=test_datapath"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/caps-man/datapath get [print show-ids]]
terraform import routeros_capsman_datapath.test_datapath "*1"
