#!/bin/bash
# One-time setup, run once from a laptop signed in to gcloud as the project owner.
# It creates what Terraform needs before it can run, then the first deployment.
# After this, GitHub Actions plans and applies every change (see README.md).
#
# Usage: infra/bootstrap.sh PROJECT_ID INFRA_LOCATION BILLING_ACCOUNT INPUTS_FILE
#   INFRA_LOCATION  where Infrastructure Manager runs, such as us-central1
#   INPUTS_FILE     a .tfvars file with every variable in variables.tf
set -euo pipefail

project=${1:?usage: bootstrap.sh PROJECT_ID INFRA_LOCATION BILLING_ACCOUNT INPUTS_FILE}
location=${2:?}
billing=${3:?}
inputs=${4:?}
cd "$(dirname "$0")"

gcloud services enable --project "$project" \
	config.googleapis.com cloudbuild.googleapis.com storage.googleapis.com \
	iam.googleapis.com cloudresourcemanager.googleapis.com serviceusage.googleapis.com \
	cloudbilling.googleapis.com billingbudgets.googleapis.com

create_sa() {
	gcloud iam service-accounts describe "$1@$project.iam.gserviceaccount.com" --project "$project" >/dev/null 2>&1 ||
		gcloud iam service-accounts create "$1" --project "$project" --display-name "$2"
}
create_sa infra-manager "Infrastructure Manager (apply)"
create_sa infra-preview "Infrastructure Manager (preview, read-only)"
manager="serviceAccount:infra-manager@$project.iam.gserviceaccount.com"
preview="serviceAccount:infra-preview@$project.iam.gserviceaccount.com"

# Applies: everything Terraform in this directory manages.
for role in roles/config.agent roles/compute.admin roles/artifactregistry.admin \
	roles/iam.serviceAccountAdmin roles/iam.serviceAccountUser roles/iam.workloadIdentityPoolAdmin \
	roles/iam.roleAdmin roles/resourcemanager.projectIamAdmin roles/monitoring.editor \
	roles/serviceusage.serviceUsageAdmin roles/storage.admin; do
	gcloud projects add-iam-policy-binding "$project" --member "$manager" --role "$role" --condition None >/dev/null
done
# Previews: read everything, change nothing.
for role in roles/config.agent roles/viewer roles/iam.securityReviewer; do
	gcloud projects add-iam-policy-binding "$project" --member "$preview" --role "$role" --condition None >/dev/null
done
# The budget lives on the billing account, not the project.
gcloud billing accounts add-iam-policy-binding "$billing" --member "$manager" --role roles/billing.costsManager >/dev/null
gcloud billing accounts add-iam-policy-binding "$billing" --member "$preview" --role roles/billing.viewer >/dev/null

# gcloud uploads infra/ here before each preview or apply.
bucket="gs://${project}_infra_manager_staging"
gcloud storage buckets describe "$bucket" >/dev/null 2>&1 ||
	gcloud storage buckets create "$bucket" --project "$project" --location "$location" --uniform-bucket-level-access

gcloud infra-manager deployments apply "projects/$project/locations/$location/deployments/bellweather" \
	--local-source . \
	--inputs-file "$inputs" \
	--service-account "projects/$project/serviceAccounts/infra-manager@$project.iam.gserviceaccount.com" \
	--tf-version-constraint "=1.5.7"

revision=$(gcloud infra-manager deployments describe \
	"projects/$project/locations/$location/deployments/bellweather" --format 'value(latestRevision)')
echo
echo "Done. Copy these outputs into the repository's Actions variables (see README.md):"
gcloud infra-manager revisions describe "$revision" --format 'yaml(applyResults.outputs)'
