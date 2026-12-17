# Release Roadmap

Each major release series carries a codename. When a `vX.Y.Z` tag is pushed,
[release.yml](../.github/workflows/release.yml) resolves the codename from the
annotated tag's `Codename:` line first and otherwise looks it up automatically
by major series in the table below.

| Series | Codename | Status |
|---|---|---|
| `0.x` | `rampart` | Current |
| `1.x` | `bastion` | Planned |
| `2.x` | `citadel` | Planned |
| `3.x` | `portcullis` | Planned |
| `4.x` | `watchtower` | Planned |
| `5.x` | `barbican` | Planned |
| `6.x` | `battlement` | Planned |
| `7.x` | `moat` | Planned |
| `8.x` | `keep` | Planned |
| `9.x` | `fortress` | Planned |

## Ideas

- Change the default policies and the logging level from the interface.
- Application profiles (`ufw app list`) in the new rule dialog.
- Route (forward) rules.
- Manage the Docker ports through the `DOCKER-USER` chain.
- Scheduled refresh of the Cloudflare ranges.

## Overriding a codename

To override the series codename for a specific release, include a `Codename:`
line in the annotated tag message:

```sh
git tag -a v1.0.0 -m "ufwi v1.0.0 (custom)" -m "Codename: custom"
git push origin v1.0.0
```
