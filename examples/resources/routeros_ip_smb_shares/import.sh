terraform import routeros_ip_smb_shares.backup "name=backup"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/smb/shares get [print show-ids]]
terraform import routeros_ip_smb_shares.backup "*1"
