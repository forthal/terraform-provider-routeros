terraform import routeros_interface_macsec.uplink "name=macsec-uplink"
#Or with the ID of RouterOS, which can be found via API or the terminal
#The command for the terminal is -> :put [/interface/macsec get [print show-ids]]
terraform import routeros_interface_macsec.uplink "*1"
