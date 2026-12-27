data "duomera_project" "acme" {
  slug = "acme"
}

output "production_url" {
  value = data.duomera_project.acme.production_url
}
