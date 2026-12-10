# Copy these into the repository's Actions variables (infra/README.md lists which goes where).

output "GCP_WORKLOAD_IDENTITY_PROVIDER" {
  value = google_iam_workload_identity_pool_provider.github.name
}

output "GCP_BUILDER_SERVICE_ACCOUNT" {
  value = google_service_account.github["builder"].email
}

output "GCP_DEPLOYER_SERVICE_ACCOUNT" {
  value = google_service_account.github["deployer"].email
}

output "GCP_INFRA_PLANNER_SERVICE_ACCOUNT" {
  value = google_service_account.github["infra_planner"].email
}

output "GCP_INFRA_APPLIER_SERVICE_ACCOUNT" {
  value = google_service_account.github["infra_applier"].email
}

output "GCP_IMAGE" {
  description = "Image name without tag or digest."
  value       = local.image_prefix
}

output "GCP_VM" {
  value = google_compute_instance.game.name
}

output "vm_ip" {
  description = "Point both domains' A records here."
  value       = google_compute_address.game.address
}
