locals {
  services = [
    "artifactregistry.googleapis.com",
    "billingbudgets.googleapis.com",
    "cloudresourcemanager.googleapis.com",
    "compute.googleapis.com",
    "config.googleapis.com",
    "iam.googleapis.com",
    "iamcredentials.googleapis.com",
    "logging.googleapis.com",
    "monitoring.googleapis.com",
    "sts.googleapis.com",
  ]

  registry = "${var.region}-docker.pkg.dev"
  # Image references the VM accepts: only digests from this repository.
  image_prefix = "${local.registry}/${var.project_id}/${google_artifact_registry_repository.server.repository_id}/server"
}

resource "google_project_service" "apis" {
  for_each           = toset(local.services)
  service            = each.value
  disable_on_destroy = false
}

# --- Images -------------------------------------------------------------------

resource "google_artifact_registry_repository" "server" {
  repository_id = "bellweather"
  location      = var.region
  format        = "DOCKER"
  description   = "Hotel Bellweather server images, one per commit on main"

  # Keep the 10 newest images, which covers rollback and stays under the 0.5 GB free allowance.
  cleanup_policy_dry_run = false
  cleanup_policies {
    id     = "keep-newest-10"
    action = "KEEP"
    most_recent_versions {
      keep_count = 10
    }
  }
  cleanup_policies {
    id     = "delete-the-rest"
    action = "DELETE"
    condition {
      tag_state = "ANY"
    }
  }

  depends_on = [google_project_service.apis]
}

# --- Network ------------------------------------------------------------------

# A network of its own, so the default network's allow-SSH-from-anywhere rule never applies.
resource "google_compute_network" "game" {
  name                    = "bellweather"
  auto_create_subnetworks = false
  depends_on              = [google_project_service.apis]
}

resource "google_compute_subnetwork" "game" {
  name          = "bellweather-${var.region}"
  network       = google_compute_network.game.id
  region        = var.region
  ip_cidr_range = "10.10.0.0/24"
}

resource "google_compute_firewall" "web" {
  name          = "bellweather-allow-web"
  network       = google_compute_network.game.id
  source_ranges = ["0.0.0.0/0"]
  target_tags   = ["bellweather"]

  allow {
    protocol = "tcp"
    ports    = ["80", "443"]
  }
  allow {
    protocol = "udp"
    ports    = ["443"]
  }
}

# SSH only through Identity-Aware Proxy: gcloud compute ssh --tunnel-through-iap.
resource "google_compute_firewall" "iap_ssh" {
  name          = "bellweather-allow-iap-ssh"
  network       = google_compute_network.game.id
  source_ranges = ["35.235.240.0/20"]
  target_tags   = ["bellweather"]

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }
}

# Standard-tier IPv4 isn't free-tier eligible either way; this is the ~$3.65/month line on the bill.
resource "google_compute_address" "game" {
  name   = "bellweather"
  region = var.region
}

# --- VM -----------------------------------------------------------------------

resource "google_compute_instance" "game" {
  name         = "bellweather"
  machine_type = "e2-micro"
  zone         = var.zone
  tags         = ["bellweather"]

  boot_disk {
    initialize_params {
      image = "cos-cloud/cos-stable"
      size  = 30
      type  = "pd-standard"
    }
  }

  network_interface {
    subnetwork = google_compute_subnetwork.game.id
    access_config {
      nat_ip = google_compute_address.game.address
    }
  }

  service_account {
    email  = google_service_account.vm.email
    scopes = ["cloud-platform"]
  }

  shielded_instance_config {
    enable_secure_boot = true
  }

  metadata = {
    # cloud-init runs this on every boot, because /etc on Container-Optimized OS starts empty each boot.
    # Changing it takes effect at the next reboot.
    user-data = templatefile("${path.module}/vm/cloud-init.yaml.tftpl", {
      caddyfile = templatefile("${path.module}/vm/Caddyfile.tftpl", {
        domain         = var.domain
        staging_domain = var.staging_domain
      })
      watcher      = file("${path.module}/vm/watcher.sh")
      registry     = local.registry
      image_prefix = local.image_prefix
    })
    google-logging-enabled  = "true"
    enable-guest-attributes = "TRUE"
    enable-oslogin          = "TRUE"
    block-project-ssh-keys  = "TRUE"
  }

  lifecycle {
    # Deploys write these two keys; Terraform must not undo a deploy.
    ignore_changes = [
      metadata["bellweather-image-production"],
      metadata["bellweather-image-staging"],
    ]
  }

  allow_stopping_for_update = true
}
