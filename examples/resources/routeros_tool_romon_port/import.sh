#The ID can be found via API or the terminal
#The command for the terminal is -> /tool/romon/port/print show-ids
terraform import routeros_tool_romon_port.all "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_tool_romon_port.all "interface=all"
