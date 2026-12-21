# The image of Camus for AWS: an AMI on Amazon Linux 2023 with Camus installed and not yet set up; the first sign-in
# runs camus-setup (see "An image for AWS" in docs/OPERATIONS.md). build.sh fills the folder of var.stage and runs
#   packer build -var stage=<folder> camus.pkr.hcl
packer {
  required_plugins {
    amazon = {
      version = ">= 1.3.0"
      source  = "github.com/hashicorp/amazon"
    }
  }
}

variable "stage" {
  type        = string
  description = "The folder build.sh filled: the programs, the seed, the catalog, the scripts."
}

variable "version" {
  type        = string
  default     = "dev"
  description = "The version of Camus, in the name of the image."
}

variable "arch" {
  type        = string
  default     = "arm64"
  description = "arm64 (Graviton, the cheaper instances) or x86_64."
  validation {
    condition     = contains(["arm64", "x86_64"], var.arch)
    error_message = "The architecture is arm64 or x86_64."
  }
}

variable "region" {
  type    = string
  default = "eu-central-1"
}

variable "instance_type" {
  type        = string
  default     = ""
  description = "The machine of the build; empty: t4g.small for arm64, t3.small for x86_64."
}

variable "volume_size" {
  type        = number
  default     = 20
  description = "The disk of the image in GB; an instance may take a larger one."
}

variable "ami_groups" {
  type        = list(string)
  default     = []
  description = "[\"all\"] makes the image public; empty, it stays with the account."
}

variable "ami_regions" {
  type        = list(string)
  default     = []
  description = "Further regions the image is copied into."
}

locals {
  instance_type = var.instance_type != "" ? var.instance_type : (var.arch == "arm64" ? "t4g.small" : "t3.small")
  stamp         = formatdate("YYYYMMDDhhmm", timestamp())
}

source "amazon-ebs" "camus" {
  region        = var.region
  instance_type = local.instance_type
  source_ami_filter {
    filters = {
      name                  = "al2023-ami-2023.*-kernel-*-${var.arch}"
      architecture          = var.arch
      "virtualization-type" = "hvm"
      "root-device-type"    = "ebs"
    }
    owners      = ["amazon"]
    most_recent = true
  }
  ssh_username = "ec2-user"

  ami_name        = "camus-${var.version}-${var.arch}-${local.stamp}"
  ami_description = "Camus ${var.version}, a content management system: sign in and run sudo camus-setup"
  ami_groups      = var.ami_groups
  ami_regions     = var.ami_regions
  # Instances of the image ask the metadata with a token only (IMDSv2).
  imds_support = "v2.0"
  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }
  launch_block_device_mappings {
    device_name           = "/dev/xvda"
    volume_size           = var.volume_size
    volume_type           = "gp3"
    delete_on_termination = true
  }
  tags = {
    Name        = "camus-${var.version}-${var.arch}"
    Application = "Camus"
    Version     = var.version
  }
  run_tags = {
    Name = "packer-camus-${var.version}"
  }
}

build {
  sources = ["source.amazon-ebs.camus"]

  provisioner "shell" {
    inline = ["mkdir -p /tmp/camus"]
  }
  provisioner "file" {
    source      = "${var.stage}/"
    destination = "/tmp/camus"
  }
  provisioner "shell" {
    inline = ["sudo bash /tmp/camus/install.sh"]
  }
}
