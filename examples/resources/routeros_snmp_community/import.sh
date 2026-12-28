#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/snmp/community get [print show-ids]]
terraform import routeros_snmp_community.test "*0"
#The name works, too. It is a secret, and Terraform shows the ID of an import in the plan.
