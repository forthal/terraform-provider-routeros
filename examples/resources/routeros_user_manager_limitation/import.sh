terraform import routeros_user_manager_limitation.test "name=test"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/user-manager/limitation get [print show-ids]]
terraform import routeros_user_manager_limitation.test "*1"
