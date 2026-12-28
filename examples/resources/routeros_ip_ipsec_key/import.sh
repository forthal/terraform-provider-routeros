terraform import routeros_ip_ipsec_key.test "name=test-key"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/ipsec/key/rsa get [print show-ids]]
terraform import routeros_ip_ipsec_key.test "*1"
