# Releasing ufwi

This guide documents how `ufwi` is tested, built, signed, and published.

## 1. Overview

Two GitHub Actions workflows automate verification and releases:

| Workflow | Trigger | Actions | Publishes? |
|---|---|---|---|
| [ci.yml](../.github/workflows/ci.yml) | Push to `main` or PR touching `*.go`, `go.mod`, `go.sum`, `locales/**/*.json`, or `ci.yml` | `gofmt` check, `go vet ./...`, `go test -count=1 ./...`, `CGO_ENABLED=0 go build -trimpath -o ufwi .` | No |
| [release.yml](../.github/workflows/release.yml) | Push of a tag matching `v*` | `go test -count=1 ./...`, builds `linux/amd64` and `linux/arm64` binaries, packages tarballs, generates `checksums.txt`, signs provenance (Sigstore/SLSA), creates GitHub Release | Yes |

Pushing commits to `main` never creates a release. A release is published automatically only when a `vX.Y.Z` tag is pushed.

## 2. Versioning

The project follows [Semantic Versioning](https://semver.org/):

- `MAJOR` (`v1.0.0`): incompatible configuration or CLI changes.
- `MINOR` (`v0.2.0`): new features in a backwards-compatible manner.
- `PATCH` (`v0.1.1`): backwards-compatible bug fixes.

Tags must use the `vX.Y.Z` format. Any tag matching `vX.Y.Z` or `vX.Y.Z-<suffix>` triggers [release.yml](../.github/workflows/release.yml); tags with a suffix (for example `v0.2.0-rc.1`) are published as pre-releases and are never offered to users of stable versions by `ufwi --update`. Other tag formats are rejected by the workflow.

The release version and optional codename are injected at build time via `-ldflags` into `main.go` (`version = "dev"`, `codename = ""`). Local builds without ldflags report `ufwi dev` on `ufwi --version`. `release.yml` resolves the codename from an explicit `Codename: <Name>` line in the annotated tag first and otherwise falls back automatically to the major series table in [ROADMAP.md](ROADMAP.md) (so `ufwi --version` prints `ufwi vX.Y.Z (<Name>)` and the GitHub Release title includes `(<Name>)`).

## 3. Release checklist

1. Update [CHANGELOG.md](../CHANGELOG.md): add a `## [X.Y.Z] - YYYY-MM-DD` section with the changes and add the comparison/tag link at the bottom (`[X.Y.Z]: https://github.com/robertocjunior/ufwi/releases/tag/vX.Y.Z`).
2. Run local checks:
   ```sh
   gofmt -l .
   go vet ./...
   go test -count=1 ./...
   ```
3. Commit and push to `main`:
   ```sh
   git add CHANGELOG.md
   git commit -m "chore: prepare vX.Y.Z"
   git push origin main
   ```
4. Wait for the **CI** workflow on `main` to pass (GitHub Actions tab or `gh run list --workflow CI`).
5. Create an annotated tag (with an optional `Codename:` line) and push it:
   ```sh
   git tag -a vX.Y.Z -m "ufwi vX.Y.Z" -m "Codename: <Name>"
   git push origin vX.Y.Z
   ```
6. Monitor the **Release** workflow (`gh run watch` or the Actions tab). Typical duration is 1–2 minutes.
7. Verify the published release page (`https://github.com/robertocjunior/ufwi/releases/tag/vX.Y.Z`) and confirm all four assets are present.

## 4. Release contents

Each release includes four assets:

- `ufwi_linux_amd64.tar.gz` (`ufwi`, `README.md`, `LICENSE`)
- `ufwi_linux_arm64.tar.gz` (`ufwi`, `README.md`, `LICENSE`)
- `install.sh`
- `checksums.txt` (SHA-256 hashes of the two tarballs and `install.sh`)

Release notes combine the installation command, the attestation verification command, and GitHub's auto-generated notes (`gh release create ... --generate-notes`). Every asset in `dist/` receives a signed Sigstore/SLSA provenance attestation via `actions/attest-build-provenance` (pinned to a commit SHA).

## 5. Verifying a release

Verify downloaded archives against `checksums.txt`:

```sh
sha256sum -c --ignore-missing checksums.txt
```

Verify the build provenance attestation with the GitHub CLI:

```sh
gh attestation verify ufwi_linux_amd64.tar.gz -R robertocjunior/ufwi
```

## 6. Installing, upgrading, and uninstalling

Install the latest release (Linux and WSL, `amd64` or `arm64`):

```sh
curl -fsSL https://raw.githubusercontent.com/robertocjunior/ufwi/main/install.sh | sh
```

Optional environment variables supported by [install.sh](../install.sh):

- `UFWI_VERSION`: specific tag to install (must start with `v`, e.g. `UFWI_VERSION=v0.1.0`). Default: `latest`.
- `UFWI_INSTALL_DIR`: installation directory. Default: `~/.local/bin`.

The script downloads the tarball and `checksums.txt`, verifies the SHA-256 digest, extracts `ufwi`, and swaps it into `UFWI_INSTALL_DIR` atomically via `mv` (replacing any existing symlink rather than following it). It does not use `sudo` and does not edit shell startup files; if `UFWI_INSTALL_DIR` is not in `PATH`, it prints the `export PATH=...` line to add.

- **Upgrade**: run `ufwi --update` or rerun the installer command.
- **Uninstall**: remove the binary (`rm -f ~/.local/bin/ufwi`) and optionally remove the configuration directory (`rm -rf ~/.config/ufwi` or `$XDG_CONFIG_HOME/ufwi`).

Note: `raw.githubusercontent.com` may serve a cached copy of `install.sh` for a few minutes after a push to `main`.

## 7. Using the GitHub web UI

Publishing via **Releases → Draft a new release** in the GitHub web UI creates the tag and triggers [release.yml](../.github/workflows/release.yml), **but the workflow will fail** at `gh release create` because the release already exists.

Recommended approach: always push the tag from the CLI and let the workflow create the release. If a release was created manually in the web UI, delete that release (keeping or recreating the tag) and re-run the workflow, or update `release.yml` to upload assets to an existing release (`gh release upload`) instead of `gh release create`.

## 8. Fixing a failed or bad release

- **Transient failure** (network, runner issue): re-run the failed workflow from the Actions tab or via `gh run rerun <run-id>`.
- **Tag needs to move before users install it**:
  ```sh
  gh release delete vX.Y.Z --cleanup-tag --yes
  git tag -d vX.Y.Z
  git tag -a vX.Y.Z -m "ufwi vX.Y.Z"
  git push origin vX.Y.Z
  ```
- **Tag already installed by users**: do not reuse or move the tag. Fix the issue on `main` and publish a new patch version (e.g. `vX.Y.Z+1`).

## 9. Troubleshooting

| Symptom | Cause | Resolution |
|---|---|---|
| Tests fail in `Release` | Regression or missing test fix on tagged commit | Fix on `main`, wait for CI, delete and recreate the tag (or bump patch version) |
| `gh release create` says release already exists | Release was created manually in the web UI | Delete the manual release and re-run the workflow (see Section 7) |
| Attestation step fails with permission error | Missing OIDC/attestation permissions | Confirm `id-token: write` and `attestations: write` in `release.yml` and check repository Settings → Actions → General → Workflow permissions |
| Installer returns 404 right after tagging | Release workflow still running, or GitHub CDN cache | Wait 1–2 minutes for the workflow to finish and retry |

## 10. Credentials

The CI and Release workflows use the built-in `GITHUB_TOKEN` automatically provided by GitHub Actions; no repository secrets are required.

Pushing commits or tags from a workstation requires your own authentication (`gh auth login`, an SSH key, or a fine-grained Personal Access Token with **Contents: Read and write** scoped to this repository). Never commit tokens or store them in git remotes, and revoke temporary tokens immediately after use.

## 11. Local development builds

Build locally with:

```sh
go build -o ufwi .
```

Local builds report `ufwi dev` on `ufwi --version`. If you symlink a local build into your `PATH` (for example `~/.local/bin/ufwi`), running `install.sh` later will replace that symlink with the downloaded release binary.

## 12. Possible automation (not enabled)

If you want releases to be prepared automatically from commits on `main` (without manual tagging), you can add a tool such as `release-please`. It reads Conventional Commits (`feat:`, `fix:`), opens a release PR with the updated `CHANGELOG.md`, and creates the `vX.Y.Z` tag upon merge, which then triggers [release.yml](../.github/workflows/release.yml). This is not configured today.
