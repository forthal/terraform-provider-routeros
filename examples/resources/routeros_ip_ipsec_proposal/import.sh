terraform import routeros_ip_ipsec_proposal.test "name=NordVPN"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/ip/ipsec/proposal get [print show-ids]]
terraform import routeros_ip_ipsec_proposal.test "*3"
