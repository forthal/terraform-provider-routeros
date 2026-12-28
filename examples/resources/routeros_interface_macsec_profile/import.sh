terraform import routeros_interface_macsec_profile.xpn "name=xpn"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/macsec/profile get [print show-ids]]
terraform import routeros_interface_macsec_profile.xpn "*1"
