terraform import routeros_user_manager_attribute.mikrotik_wireless_comment "name=Mikrotik-Wireless-Comment"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/user-manager/attribute get [print show-ids]]
terraform import routeros_user_manager_attribute.mikrotik_wireless_comment "*1"
