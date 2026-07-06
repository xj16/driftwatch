# Committed Terraform definitions that Driftwatch treats as the source of truth.
# These use the libvirt provider shape so the bundled libvirt/local demo
# provider can be compared against them directly.

terraform {
  required_providers {
    libvirt = {
      source = "dmacvicar/libvirt"
    }
  }
}

provider "libvirt" {
  uri = "qemu:///system"
}

resource "libvirt_domain" "web" {
  name    = "web-server"
  vcpu    = 2
  memory  = 2048
  running = true
}

resource "libvirt_domain" "db" {
  name    = "db-server"
  vcpu    = 4
  memory  = 8192
  running = true
}

resource "libvirt_network" "app_net" {
  name      = "app-net"
  mode      = "nat"
  addresses = ["10.10.0.0/24"]
}
