#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/queue/interface get [print show-ids]]
terraform import routeros_queue_interface.wan "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_queue_interface.wan "interface=ether1"
