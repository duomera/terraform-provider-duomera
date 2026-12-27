resource "duomera_branch" "staging" {
  project_id = duomera_project.acme.id
  name       = "staging"
  stage      = "staging"
  odoo_conf  = { log_level = "debug_sql" }

  # Run the repository's tests on each of its builds.
  staging_tests = "all"
}
