variable "shop_api_key" {
  type      = string
  sensitive = true
}

# Production's branch comes with the project.
resource "duomera_environment_variable" "shop_key" {
  branch_id = duomera_project.acme.production_branch_id
  name      = "SHOP_API_KEY"
  value     = var.shop_api_key
}
