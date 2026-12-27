# Terraform provider for Duomera

Manages Odoo projects hosted on [Duomera](https://duomera.com): projects, their development and staging branches, custom domains and environment variables.

```hcl
terraform {
  required_providers {
    duomera = {
      source  = "duomera/duomera"
      version = "~> 0.1"
    }
  }
}

provider "duomera" {
  url = "https://paas.duomera.com"
}

data "duomera_project" "acme" {
  slug = "acme"
}
```

It needs an API token with **Read and write** access, made under **API tokens** in the dashboard's account menu. Give it to Terraform as `DUOMERA_TOKEN`.

| Resource | What it manages | Import id |
| --- | --- | --- |
| [`duomera_project`](docs/resources/project.md) | A project and its production: repository, Odoo version, plan | id or slug |
| [`duomera_branch`](docs/resources/branch.md) | A development or staging branch | `<project id>/<branch>` |
| [`duomera_domain`](docs/resources/domain.md) | A custom domain of production | `<project id>/<hostname>` |
| [`duomera_environment_variable`](docs/resources/environment_variable.md) | A variable of one branch | `<branch id>/<NAME>` |
| [`duomera_stage_environment_variable`](docs/resources/stage_environment_variable.md) | A variable of every branch of a stage | `<project id>/<stage>/<NAME>` |

The data sources [`duomera_project`](docs/data-sources/project.md) and [`duomera_branch`](docs/data-sources/branch.md) read what exists already. [`examples/complete`](examples/complete/main.tf) puts them together.

**A project is never replaced.** That would delete production's database, files and backups. What can't change in place is refused when planning, with what to do instead.

## Build it yourself

Go 1.26 or later:

```sh
go build -o ~/.terraform.d/duomera/terraform-provider-duomera .
```

Tell Terraform to use that build in `~/.terraformrc`; it then needs no `terraform init` for this provider:

```hcl
provider_installation {
  dev_overrides { "duomera/duomera" = "/Users/you/.terraform.d/duomera" }
  direct {}
}
```

`docs/` is made from the schema, `templates/` and `examples/`. After changing any of them:

```sh
go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0 generate --provider-name duomera
```

## Licence

[Mozilla Public License 2.0](LICENSE).
