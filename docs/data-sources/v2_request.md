# ibmtechzone_v2_request (Data Source)

Reads a TechZone V2 reservation request by ID without changing it.

```hcl
data "ibmtechzone_v2_request" "existing" {
  id = var.request_id
}
```

`status`, `environment_status`, `start_date`, and `end_date` describe the
request and its single environment. Dates are normalized to UTC; absent dates
and an absent environment are null. Requests with multiple environments fail
rather than selecting one.

The sensitive attributes `aws_console_url`, `ddr_tfc_role_arn`, and
`ddr_hosted_zone_name` are populated from named environment outputs only when
both statuses are `Ready`. Missing or non-ready outputs are null. Other
environment output values are not exported. Sensitive attributes still reside
in Terraform state; protect access to state.

This data source does not provision, extend, or destroy a request. It does not
migrate or manage the existing `ibmtechzone_reservation` resource.
