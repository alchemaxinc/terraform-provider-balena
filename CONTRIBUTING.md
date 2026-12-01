# Contributing to Terraform Provider for Balena Cloud

Thank you for your interest in contributing! This document covers the process for contributing to this project.

## Requirements

- [Go](https://golang.org/doc/install)
- [Terraform](https://developer.hashicorp.com/terraform/downloads)
- [Node.js](https://nodejs.org/) 22.18 or later. CI uses the current LTS. The make targets install Prettier, ESLint and their plugins with `npm ci`.

## Getting Started

1. Fork the repository
2. Clone your fork: `git clone git@github.com:YOUR_USER/terraform-provider-balena.git`
3. Create a branch: `git checkout -b feat/my-feature`
4. Make your changes
5. Run checks: `make lint && make test-unit`
6. Commit using [Conventional Commits](https://www.conventionalcommits.org/): `git commit -m "feat: add widget resource"`
7. Push and open a pull request against `main`

## Repository Layout

| Path                 | Contents                                                                                     |
| -------------------- | -------------------------------------------------------------------------------------------- |
| `internal/model/`    | Loads and validates the embedded model and its overlay. See [`data/`](internal/model/data).  |
| `internal/pine/`     | The client for the Pine (OData) API, with the retry rules and the filter encoding.           |
| `internal/provider/` | The provider, with one generic resource and one generic data source.                         |
| `tools/model/`       | The TypeScript tool that dumps the API model of `balena-sdk` to `model.json`.                |
| `tools/modelcompat/` | Decides the release of a model change and writes the model pull request.                     |
| `tools/docs/`        | Writes the generated examples, and sets the sidebar group of each generated page in `docs/`. |
| `templates/`         | The `tfplugindocs` templates of the documentation.                                           |
| `docs/`, `examples/` | The generated documentation and examples. `make docs` writes them.                           |

## Development

```shell
make build              # Build the provider
make install            # Install locally
make test-unit          # Unit tests
make test-integration   # Integration tests (requires BALENA_API_TOKEN)
make lint               # Run golangci-lint, ESLint and Prettier
make format             # Format and fix the files with golangci-lint, ESLint and Prettier
make vet                # Run go vet
make docs               # Generate the examples and the documentation
make validate-examples  # Validate the example configurations
make model SDK_VERSION=<version> REPORT=<file>
```

Do not edit `docs/` or a generated example by hand. Run `make docs`. It runs the pinned version of `tfplugindocs` with `go run`, so you do not install it. A generated example starts with `# This example is generated from the Balena model.` The provider has no hand-written resources. Schemas come from `internal/model/data/model.json`.

### Regenerating the model

`make model SDK_VERSION=<version> REPORT=<file>` regenerates `internal/model/data/model.json` from the newest `types/v<N>.d.ts` of that `balena-sdk` version. `SDK_VERSION=latest` works. `REPORT` lists the members that the dump skipped. The dump stops on an SBVR type that `KINDS` in `tools/model/dump.ts` does not map. The tool is TypeScript. The target needs Node 22.18 or later (CI uses the current LTS) and runs Prettier on `internal/model/data/`.

The dump also reads the [Balena API resource pages](https://docs.balena.io/reference/api/resources). Each page names
its `/v<N>/<resource>` endpoint. The dump gives that page to the entity with that name or synonym, as `docsUrl`. If
the dump cannot read the pages, it keeps the earlier links and writes the problem in `REPORT`.

### Model refresh

A daily workflow dumps the model of the latest `balena-sdk` and compares it with `main`:

- If only the `balena-sdk` version or a `docsUrl` changed, the workflow opens no pull request.
- If the entities changed, it opens `feat: update the Balena API model`. The pull request lists the changed fields
  and the sensitivity of each new field. It merges after the required checks pass, and makes a minor release.
- If the API version changed, for example from v7 to v8, it opens `feat!: update the Balena API model`. A person must
  merge it. It makes a major release.
- While a model pull request is open, the workflow opens no other pull request.

A weekly workflow compares the model with the live API. Drift fails the run. If the key can read new sets, the
workflow opens a pull request that adds them to the baseline.

### Tests

- **Unit tests:** `make test-unit` runs `go test ./...`. It needs no network. It uses the fake Pine server in `internal/pine/pinetest`.
- **Integration tests:** `make test-integration` sets `TF_ACC=1`, uses the `integration` build tag and has a timeout of 120 minutes. It needs `BALENA_API_TOKEN` (a user key). Set `BALENA_TEST_ORG_ID` to reuse one organization instead of creating `tf_acc_*` organizations. The CI key cannot delete organizations.
- **Conformance test:** this checks the model against the live API. Run it alone with `go test -count=1 -tags=integration -run TestConformance ./internal/provider/` and `BALENA_API_TOKEN`. Set `BALENA_WRITE_VISIBILITY=1` to also rewrite `internal/model/data/visibility.json` when the check passes.
- **Model tool tests:** run `npm --prefix tools/model ci --ignore-scripts`, then `npm --prefix tools/model run typecheck` and `npm --prefix tools/model test`.

## Code Style

The repository enforces one style, so a review does not discuss it. `make format` fixes most findings, and `make lint`
shows the rest. CI runs the same targets.

- **Go:** `.golangci.yml` sets the linters and the `gofumpt` and `goimports` formatters. The `Makefile` pins the
  version of golangci-lint.
- **TypeScript:** `tools/model/eslint.config.ts` uses the `strictTypeChecked` and `stylisticTypeChecked` rules of
  typescript-eslint.
- **Other files:** `.prettierrc.json` formats Markdown, JSON, YAML and TypeScript, and sorts the imports and the JSON
  keys. The root `package.json` pins the version of Prettier.

## Stacked Pull Requests

Each pull request in a stack targets the branch below it. Open them as drafts. Merge only when the whole stack is approved.

1. Merge from the bottom up, with squash.
2. After each merge, run `git fetch`.
3. Rebase the next branch: `git rebase --onto origin/main <old base tip> <next branch> --update-refs`.
4. Run `git push --force-with-lease` for the remaining stack branches only.
5. Read `HEAD` again before every rebase.

## Release Process

This repository follows semantic versioning with an automated release pipeline:

1. Development work happens on feature branches off `main`.
2. PRs are opened against `main`.
3. On merge to `main`, [semantic-release](https://github.com/semantic-release/semantic-release) analyses conventional commits, determines the next version, creates the version tag, and publishes a GitHub release.
4. [GoReleaser](https://goreleaser.com) builds multi-platform binaries and attaches them to the release.
5. After the release, a separate `update-provider-version-examples` workflow runs [`sync-terraform-version-in-docs`](https://github.com/alchemaxinc/composite-toolbox/tree/main/sync-terraform-version-in-docs) (from `alchemaxinc/composite-toolbox`) to rewrite the `~> N` provider version constraint in `README.md` and `examples/provider/provider.tf` to match the new major version, regenerates `docs/` with `tfplugindocs`, and opens an auto-merging pull request with the result. This keeps the examples on the newly published major version in sync, though the very next release after a major bump may briefly show a stale constraint until that pull request merges.

CI runs `sync-terraform-version-in-docs` in `check` mode on every pull request, verifying `README.md` and `examples/provider/provider.tf` agree on the same version constraint.

### Commit Convention

- `feat:` — new feature (minor bump)
- `fix:` — bug fix (patch bump)
- `feat!:` / `BREAKING CHANGE:` — breaking change (major bump)
- `chore:`, `docs:`, `ci:`, `refactor:`, `test:` — no release

The repository squash-merges pull requests, so the pull request title must follow this convention. The commitlint check lints the commit messages and the title, and runs again when the title changes. semantic-release releases only on `feat`, `fix`, `perf` and `!`.
