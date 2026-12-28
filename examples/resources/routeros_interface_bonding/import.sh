terraform import routeros_interface_bonding.test "name=bonding-test"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/bonding get [print show-ids]]
terraform import routeros_interface_bonding.test "*0"
