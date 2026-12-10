variable "project_id" {
  description = "Google Cloud project that holds everything."
  type        = string
}

variable "region" {
  description = "A free-tier region: us-west1, us-central1 or us-east1."
  type        = string

  validation {
    condition     = contains(["us-west1", "us-central1", "us-east1"], var.region)
    error_message = "The e2-micro free tier only covers us-west1, us-central1 and us-east1."
  }
}

variable "zone" {
  description = "Zone for the VM, inside var.region, such as us-west1-b."
  type        = string
}

variable "domain" {
  description = "Production host name, such as hotel.example.com."
  type        = string
}

variable "staging_domain" {
  description = "Staging host name, such as staging.hotel.example.com."
  type        = string
}

variable "github_repository" {
  description = "owner/name of the only repository allowed to sign in through Workload Identity Federation."
  type        = string
  default     = "geoffnin/hotel-bellweather"
}

variable "alert_email" {
  sensitive   = true
  description = "Where budget and uptime alerts go."
  type        = string
}

variable "billing_account" {
  sensitive   = true
  description = "Billing account ID (XXXXXX-XXXXXX-XXXXXX) for the budget."
  type        = string
}

variable "monthly_budget_usd" {
  description = "Budget that triggers email alerts at 50%, 90% and 100%. It alerts; it does not cap spending."
  type        = number
  default     = 5
}
