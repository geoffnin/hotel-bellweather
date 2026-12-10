#!/bin/bash
# Prints the .tfvars file Infrastructure Manager gets: the INFRA_INPUTS repository
# variable (plain settings, one `name = "value"` per line) plus the two values kept as
# secrets so they never show in public logs or plans.
set -euo pipefail
: "${INPUTS:?set the INFRA_INPUTS repository variable (see infra/README.md)}"
: "${ALERT_EMAIL:?set the ALERT_EMAIL secret}" "${BILLING_ACCOUNT:?set the GCP_BILLING_ACCOUNT secret}"
printf '%s\n' "$INPUTS"
printf 'alert_email = "%s"\nbilling_account = "%s"\n' "$ALERT_EMAIL" "$BILLING_ACCOUNT"
