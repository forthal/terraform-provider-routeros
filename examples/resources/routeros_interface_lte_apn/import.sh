terraform import routeros_interface_lte_apn.test "name=apn1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/lte/apn get [print show-ids]]
terraform import routeros_interface_lte_apn.test "*3"
