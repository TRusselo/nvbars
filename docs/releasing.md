# Releasing

## 1. Publish the image

Merge to `main`, then tag a version:

```sh
git tag v0.1.0 && git push origin v0.1.0
```

The `release` workflow tests, builds and pushes `ghcr.io/trusselo/nvbars`. After the first run, open the package's settings on GitHub and set its visibility to **Public**, or nobody can pull it.

## 2. Check it on a real server

Install from `templates/nvbars.xml` on Unraid using the published image, and confirm the cards and containers show up.

## 3. Submit to Community Apps

Rules: <https://ca.unraid.net/submit/help>

| Requirement | Where |
| --- | --- |
| Public, active repository | GitHub |
| OSI-approved license in the root | `LICENSE` (GPL-3.0) |
| `ca_profile.xml` in the root with a non-empty `<Profile>` | `ca_profile.xml` |
| One XML per app, with `<Name>`, `<Repository>`, `<Overview>`, `<Support>` / `<Project>`, `<TemplateURL>` | `templates/nvbars.xml` |
| Image exists in a registry | step 1 |

`go test ./internal/ca` checks the files in this table.

Then, at <https://ca.unraid.net/submit/new>, run **Validate** and **Scan**, fix anything they report, and submit. The scan may question `--pid=host`: it is needed because NVML reports host process IDs.

Optional but recommended: start a support thread on the Unraid forums, then put its URL in `<Support>` in the template and in `<Forum>` in `ca_profile.xml`.

Before each later release, update `<Changes>` and `<Date>` in the template if you add them.
