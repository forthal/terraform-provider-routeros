terraform import routeros_system_script.script "name=my_script"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/system/script get [print show-ids]]
terraform import routeros_system_script.script "*1"
