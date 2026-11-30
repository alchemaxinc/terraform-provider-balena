# Contributing to Terraform Provider for Balena Cloud

Thank you for your interest in contributing! This document covers the process for contributing to this project.

## Requirements

- [Go](https://golang.org/doc/install)
- [Terraform](https://developer.hashicorp.com/terraform/downloads)
- [Node.js](https://nodejs.org/) (used to run `prettier` via `npx` during lint/format/docs, and to run `tools/model`, which is TypeScript and needs Node 22.18 or later; CI uses the current LTS)
- [golangci-lint](https://golangci-lint.run/welcome/install-local/)
- [prettier](https://prettier.io/docs/en/install.html) (for formatting documentation)

## Getting Started

1. Fork the repository
2. Clone your fork: `git clone git@github.com:YOUR_USER/terraform-provider-balena.git`
3. Create a branch: `git checkout -b feat/my-feature`
4. Make your changes
5. Run checks: `make lint && make test-unit`
6. Commit using [Conventional Commits](https://www.conventionalcommits.org/): `git commit -m "feat: add widget resource"`
7. Push and open a pull request against `main`

## Development

```shell
make build              # Build the provider
make install            # Install locally
make test-unit          # Unit tests
make test-integration   # Integration tests (requires BALENA_API_TOKEN)
make lint               # Run golangci-lint and prettier
make format             # Format Go and Prettier files
make vet                # Run go vet
make docs               # Generate the examples and the documentation
make validate-examples  # Validate the example configurations
make model SDK_VERSION=<version> REPORT=<file>
```

Do not edit `docs/` or a generated example by hand. Run `make docs`. It runs the pinned version of `tfplugindocs` with `go run`, so you do not install it. A generated example starts with `# This example is generated from the Balena model.` The provider has no hand-written resources. Schemas come from `internal/model/data/model.json`.

### Regenerating the model

`make model SDK_VERSION=<version> REPORT=<file>` regenerates `internal/model/data/model.json` from the newest `types/v<N>.d.ts` of that `balena-sdk` version. `SDK_VERSION=latest` works. `REPORT` lists the members that the dump skipped. The dump stops on an SBVR type that `KINDS` in `tools/model/dump.ts` does not map. The tool is TypeScript. The target needs Node 22.18 or later (CI uses the current LTS) and runs Prettier on `internal/model/data/`.

### Tests

- **Unit tests:** `make test-unit` runs `go test ./...`. It needs no network. It uses the fake Pine server in `internal/pine/pinetest`.
- **Integration tests:** `make test-integration` sets `TF_ACC=1`, uses the `integration` build tag and has a timeout of 120 minutes. It needs `BALENA_API_TOKEN` (a user key). Set `BALENA_TEST_ORG_ID` to reuse one organization instead of creating `tf_acc_*` organizations. The CI key cannot delete organizations.
- **Conformance test:** this checks the model against the live API. Run it alone with `go test -count=1 -tags=integration -run TestConformance ./internal/provider/` and `BALENA_API_TOKEN`. Set `BALENA_WRITE_VISIBILITY=1` to also rewrite `internal/model/data/visibility.json` when the check passes.
- **Model tool tests:** run `npm --prefix tools/model ci --ignore-scripts`, then `npm --prefix tools/model run typecheck` and `npm --prefix tools/model test`.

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
