terraform import routeros_zerotier_controller.test "name=test"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/zerotier/controller get [print show-ids]]
terraform import routeros_zerotier_controller.test "*1"
