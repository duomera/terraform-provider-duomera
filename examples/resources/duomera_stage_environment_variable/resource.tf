# Every staging branch gets it.
resource "duomera_stage_environment_variable" "staging_api" {
  project_id = duomera_project.acme.id
  stage      = "staging"
  name       = "SHOP_API_URL"
  value      = "https://sandbox.shop.example"
}
