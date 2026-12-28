terraform import routeros_system_user_group.terraform "name=terraform"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/user/group get [print show-ids]]
terraform import routeros_system_user_group.terraform "*1"
