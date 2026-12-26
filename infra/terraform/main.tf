# The local cluster as code. It creates nothing in any cloud and costs nothing.
terraform {
  required_version = ">= 1.17"
  required_providers {
    kind = {
      source  = "tehcyx/kind" # maintained by the community, not by HashiCorp
      version = "0.13.0"
    }
  }
}

variable "name" {
  description = "Name of the kind cluster."
  type        = string
  default     = "safeship"
}

variable "ports" {
  description = "Port on this computer for each service."
  type        = object({ gateway = number, prometheus = number, grafana = number })
  default     = { gateway = 8080, prometheus = 9090, grafana = 3000 }
}

locals {
  node_ports = { gateway = 30080, prometheus = 30090, grafana = 30030 }
}

resource "kind_cluster" "this" {
  name            = var.name
  node_image      = "kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5"
  kubeconfig_path = pathexpand("~/.kube/config")
  wait_for_ready  = true

  kind_config {
    kind        = "Cluster"
    api_version = "kind.x-k8s.io/v1alpha4"

    containerd_config_patches = [
      <<-TOML
      [plugins."io.containerd.cri.v1.images".registry]
        config_path = "/etc/containerd/certs.d"
      TOML
    ]

    node {
      role = "control-plane"
      dynamic "extra_port_mappings" {
        for_each = local.node_ports
        content {
          container_port = extra_port_mappings.value
          host_port      = var.ports[extra_port_mappings.key]
          listen_address = "127.0.0.1"
        }
      }
    }
  }
}

output "context" {
  value = kind_cluster.this.context_name
}
