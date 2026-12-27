resource "duomera_domain" "erp" {
  project_id = duomera_project.acme.id
  hostname   = "erp.example.com"
  primary    = true
}

output "point_dns_at" {
  value = duomera_domain.erp.target
}
