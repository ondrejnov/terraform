resource "lvm_logical_volume" "example" {
  name         = "example"
  size         = 10
  volume_group = "vg0"
}
