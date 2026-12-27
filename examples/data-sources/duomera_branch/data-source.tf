data "duomera_project" "acme" {
  slug = "acme"
}

data "duomera_branch" "production" {
  project_id = data.duomera_project.acme.id
  name       = "main"
}
