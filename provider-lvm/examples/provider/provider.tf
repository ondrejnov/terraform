terraform {
  required_providers {
    lvm = {
      source = "github.com/ondrejnov/lvm"
    }
  }
}

provider "lvm" {}
