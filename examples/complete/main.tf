terraform {
  required_providers {
    duomera = {
      source  = "duomera/duomera"
      version = "~> 0.1"
    }
  }
}

# The token comes from DUOMERA_TOKEN: an API token with Read and write access.
provider "duomera" {
  url = "https://paas.duomera.com"
}

variable "gitlab_token" {
  type      = string
  sensitive = true
}

variable "shop_api_key" {
  type      = string
  sensitive = true
}

resource "duomera_project" "acme" {
  slug              = "acme"
  git_provider      = "gitlab"
  git_token         = var.gitlab_token
  repo_owner        = "acme"
  repo_name         = "odoo"
  odoo_version      = "19.0"
  production_branch = "main"
  geo               = "europe"

  production_workers = 2
  staging_branches   = 1
  storage_gb         = 20

  # Production stays on this Odoo commit (one of `duomera odoo-commits 19.0`) until changed; "latest" follows the
  # platform's daily snapshot.
  production_odoo_revision = "latest"
}

resource "duomera_branch" "staging" {
  project_id = duomera_project.acme.id
  name       = "staging"
  stage      = "staging"
  odoo_conf  = { log_level = "debug_sql" }

  # Try Odoo's newest fixes on staging first.
  odoo_revision = "latest"

  # Run the repository's tests on each staging build (off by default; "custom" runs staging_test_tags).
  staging_tests = "all"
}

resource "duomera_environment_variable" "shop_key" {
  branch_id = duomera_project.acme.production_branch_id
  name      = "SHOP_API_KEY"
  value     = var.shop_api_key
}

# Every staging branch gets it (a branch's own duomera_environment_variable of the same name wins).
resource "duomera_stage_environment_variable" "staging_api" {
  project_id = duomera_project.acme.id
  stage      = "staging"
  name       = "SHOP_API_URL"
  value      = "https://sandbox.shop.example"
}

resource "duomera_domain" "erp" {
  project_id = duomera_project.acme.id
  hostname   = "erp.acme.example"
  primary    = true
}

output "point_dns_at" {
  value = duomera_domain.erp.target
}

output "monthly_price_eur" {
  value = duomera_project.acme.monthly_price_cents / 100
}
