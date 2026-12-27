resource "duomera_project" "acme" {
  slug              = "acme"
  repo_owner        = "acme"
  repo_name         = "odoo"
  odoo_version      = "19.0"
  production_branch = "main"
  geo               = "europe"

  production_workers = 2
  staging_branches   = 1
  storage_gb         = 20
}

# A repository on GitLab, Bitbucket or Gitea needs its access token.
variable "gitlab_token" {
  type      = string
  sensitive = true
}

resource "duomera_project" "shop" {
  slug              = "acme-shop"
  git_provider      = "gitlab"
  git_token         = var.gitlab_token
  repo_owner        = "acme"
  repo_name         = "shop"
  odoo_version      = "19.0"
  production_branch = "main"
}
