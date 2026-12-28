terraform import routeros_system_user.test "name=test-user-1"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/user get [print show-ids]]
terraform import routeros_system_user.test "*1"
