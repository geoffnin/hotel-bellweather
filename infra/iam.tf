# --- The VM's own identity ------------------------------------------------------

resource "google_service_account" "vm" {
  account_id   = "bellweather-vm"
  display_name = "Bellweather VM"
  depends_on   = [google_project_service.apis]
}

resource "google_project_iam_member" "vm" {
  for_each = toset(["roles/logging.logWriter", "roles/monitoring.metricWriter"])
  project  = var.project_id
  role     = each.value
  member   = google_service_account.vm.member
}

resource "google_artifact_registry_repository_iam_member" "vm_pull" {
  repository = google_artifact_registry_repository.server.name
  location   = var.region
  role       = "roles/artifactregistry.reader"
  member     = google_service_account.vm.member
}

# --- GitHub Actions through Workload Identity Federation ------------------------

resource "google_iam_workload_identity_pool" "github" {
  workload_identity_pool_id = "github"
  display_name              = "GitHub Actions"
  depends_on                = [google_project_service.apis]
}

resource "google_iam_workload_identity_pool_provider" "github" {
  workload_identity_pool_id          = google_iam_workload_identity_pool.github.workload_identity_pool_id
  workload_identity_pool_provider_id = "github-actions"
  display_name                       = "GitHub Actions OIDC"

  attribute_mapping = {
    "google.subject"        = "assertion.sub"
    "attribute.repository"  = "assertion.repository"
    "attribute.ref"         = "assertion.ref"
    "attribute.event_name"  = "assertion.event_name"
    "attribute.environment" = "'environment' in assertion ? assertion.environment : 'none'"
  }
  # Tokens from any other repository, forks included, are refused outright.
  attribute_condition = "assertion.repository == '${var.github_repository}'"

  oidc {
    issuer_uri = "https://token.actions.githubusercontent.com"
  }
}

locals {
  pool = google_iam_workload_identity_pool.github.name
  github_principals = {
    # Only workflows running for main push images.
    builder = ["principalSet://iam.googleapis.com/${local.pool}/attribute.ref/refs/heads/main"]
    # Only jobs in the staging or production environment deploy. The environments' own
    # rules (main only; server/v* tags and Geoff's approval) decide who reaches them.
    deployer = [
      "principalSet://iam.googleapis.com/${local.pool}/attribute.environment/staging",
      "principalSet://iam.googleapis.com/${local.pool}/attribute.environment/production",
    ]
    # Pull requests from this repository's own branches. Forks get no OIDC token.
    infra_planner = ["principalSet://iam.googleapis.com/${local.pool}/attribute.event_name/pull_request"]
    # Only the infra environment, which requires Geoff's approval.
    infra_applier = ["principalSet://iam.googleapis.com/${local.pool}/attribute.environment/infra"]
  }
}

resource "google_service_account" "github" {
  for_each     = local.github_principals
  account_id   = "gh-${replace(each.key, "_", "-")}"
  display_name = "GitHub Actions ${replace(each.key, "_", " ")}"
  depends_on   = [google_project_service.apis]
}

resource "google_service_account_iam_member" "github_wif" {
  for_each = merge([
    for name, principals in local.github_principals : {
      for p in principals : "${name} ${p}" => { name = name, principal = p }
    }
  ]...)
  service_account_id = google_service_account.github[each.value.name].name
  role               = "roles/iam.workloadIdentityUser"
  member             = each.value.principal
}

# Builder: push images.
resource "google_artifact_registry_repository_iam_member" "builder_push" {
  repository = google_artifact_registry_repository.server.name
  location   = var.region
  role       = "roles/artifactregistry.writer"
  member     = google_service_account.github["builder"].member
}

# Deployer: look up an image's digest, set this one VM's metadata, read its deploy reports.
resource "google_artifact_registry_repository_iam_member" "deployer_read" {
  repository = google_artifact_registry_repository.server.name
  location   = var.region
  role       = "roles/artifactregistry.reader"
  member     = google_service_account.github["deployer"].member
}

resource "google_project_iam_custom_role" "deploy_instance" {
  role_id     = "bellweatherDeployInstance"
  title       = "Bellweather deploy (instance)"
  description = "Write the image key in the game VM's metadata and read the watcher's report."
  permissions = [
    "compute.instances.get",
    "compute.instances.getGuestAttributes",
    "compute.instances.setMetadata",
  ]
}

resource "google_project_iam_custom_role" "deploy_operations" {
  role_id     = "bellweatherDeployOperations"
  title       = "Bellweather deploy (operations)"
  description = "Lets gcloud wait for the metadata update it started."
  permissions = ["compute.zoneOperations.get"]
}

resource "google_compute_instance_iam_member" "deployer" {
  instance_name = google_compute_instance.game.name
  zone          = var.zone
  role          = google_project_iam_custom_role.deploy_instance.id
  member        = google_service_account.github["deployer"].member
}

resource "google_project_iam_member" "deployer_operations" {
  project = var.project_id
  role    = google_project_iam_custom_role.deploy_operations.id
  member  = google_service_account.github["deployer"].member
}

# Changing metadata on a VM that runs as a service account requires acting as that account.
resource "google_service_account_iam_member" "deployer_acts_as_vm" {
  service_account_id = google_service_account.vm.name
  role               = "roles/iam.serviceAccountUser"
  member             = google_service_account.github["deployer"].member
}

# --- Infrastructure Manager callers ------------------------------------------------
# infra/bootstrap.sh creates the two accounts Terraform itself runs as:
#   infra-manager  applies, with broad roles
#   infra-preview  plans, read-only
# The GitHub identities below only ask Infrastructure Manager to run as one of them.

data "google_service_account" "infra_manager" {
  account_id = "infra-manager"
}

data "google_service_account" "infra_preview" {
  account_id = "infra-preview"
}

resource "google_project_iam_member" "infra_callers" {
  for_each = toset(["infra_planner", "infra_applier"])
  project  = var.project_id
  role     = "roles/config.admin"
  member   = google_service_account.github[each.value].member
}

resource "google_service_account_iam_member" "planner_acts_as_preview" {
  service_account_id = data.google_service_account.infra_preview.name
  role               = "roles/iam.serviceAccountUser"
  member             = google_service_account.github["infra_planner"].member
}

resource "google_service_account_iam_member" "applier_acts_as_manager" {
  service_account_id = data.google_service_account.infra_manager.name
  role               = "roles/iam.serviceAccountUser"
  member             = google_service_account.github["infra_applier"].member
}

# gcloud uploads infra/ to this bucket before each preview or apply; bootstrap.sh creates it.
resource "google_storage_bucket_iam_member" "infra_callers_upload" {
  for_each = toset(["infra_planner", "infra_applier"])
  bucket   = "${var.project_id}_infra_manager_staging"
  role     = "roles/storage.admin"
  member   = google_service_account.github[each.value].member
}
