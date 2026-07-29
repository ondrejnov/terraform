terraform {
  required_providers {
    lvm = {
      source = "github.com/ondrejnov/lvm"
    }
  }
}

provider "lvm" {}

# To manage LVM on a remote host instead:
# provider "lvm" {
#   ssh {
#     host = "storage.example.com"
#     user = "root"
#   }
# }
