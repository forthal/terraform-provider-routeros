#The ID can be found via API or the terminal
#The command for the terminal is -> :put [/ip/smb/users get [print show-ids]]
terraform import routeros_ip_smb_users.backup "*1"
#Or you can import a resource using one of its attributes
terraform import routeros_ip_smb_users.backup "name=backup"
