terraform import routeros_snmp_community.test "name=private"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/snmp/community get [print show-ids]]
terraform import routeros_snmp_community.test "*0"
