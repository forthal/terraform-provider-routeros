variable "mqtt_password" {
  type      = string
  sensitive = true
}

resource "routeros_iot_mqtt_brokers" "home" {
  name         = "home"
  address      = "mqtt.example.com"
  port         = 8883
  ssl          = true
  auto_connect = true
  client_id    = "router-a"
  username     = "router-a"
  password     = var.mqtt_password
}
