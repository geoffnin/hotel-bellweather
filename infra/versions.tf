terraform {
  # Infrastructure Manager runs this exact version (see .github/workflows/infra.yml).
  # Its binary plans only open with the same Terraform release.
  required_version = "= 1.5.7"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
}

provider "google" {
  project = var.project_id
  region  = var.region
  zone    = var.zone

  # The Billing Budgets API needs a quota project when called as a service account.
  user_project_override = true
  billing_project       = var.project_id
}
