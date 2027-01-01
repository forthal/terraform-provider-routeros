terraform import routeros_tool_netwatch.test "name=watch-google-pdns"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/tool/netwatch get [print show-ids]]
terraform import routeros_tool_netwatch.test "*1"
