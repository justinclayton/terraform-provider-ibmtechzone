# ibmtechzone_ddr_v2_request (Resource)

Creates and reads a DDR AWS V2 request. This is a separate resource type; it
does not migrate or replace `ibmtechzone_reservation` state.

```hcl
resource "ibmtechzone_ddr_v2_request" "example" {
  name                         = "DDR AWS"
  collection_id                = var.collection_id
  platform_id                  = var.platform_id
  owner                        = var.owner_email
  purpose                      = "Demo"
  opportunity_id               = var.opportunity_id
  account_pool                 = var.account_pool
  additional_account_users     = var.owner_email
  hcp_org                      = var.hcp_org
  hcp_project                  = var.hcp_project
  template                     = var.template
  duration_days                = 4
  timeout_minutes              = 30
  allow_unverified_reclamation = false
}
```

If polling fails after creation, the provider returns a warning and the request
ID in Terraform state. Terraform receives that state only when the create call
returns; an interrupted provider or a lost create response may still leave an
accepted request without an ID in state. Investigate before retrying.
Refresh errors, including 404, never remove state. The provider does not
automatically extend expired requests or recreate missing requests. Changes to
identity fields or duration require replacement.

`status`, `environment_status`, `start_date`, and `end_date` reflect the
request and its environment. `aws_console_url`, `ddr_tfc_role_arn`, and
`ddr_hosted_zone_name` are sensitive and are null until both statuses are
`Ready`. Sensitive values remain in Terraform state.

Destroy is blocked unless `allow_unverified_reclamation` is explicitly true.
When enabled, the provider sends the observed V2 delete and waits for request
and environment status confirmation. Those statuses do not prove AWS
account-pool reclamation; verify it separately. An ambiguous deletion retains
state and is not automatically sent again.
