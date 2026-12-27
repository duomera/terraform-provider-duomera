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
