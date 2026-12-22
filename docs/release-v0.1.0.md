# ConfigX v0.1.0 release checklist

**Status — unpublished.** The proposed first binary target is Linux amd64.
The milestone commit is `f62d03810c44fae4e95fe7550a743ccc9ef1116846fa1260ab8db373a375f83a`.
Record the final release commit and artifact digests in the release notes.

## Local verification

- [x] Confirm a clean milestone build on Linux amd64 with Go 1.25.0.
      Check the revision and `vcs.modified=false` with `go version -m ./configx`.
- [x] Run `task check` on the milestone. This covers Go race tests, vet,
      pinned schemas, terminal workflows, export checks and VM seed preparation.
- [x] Round-trip 32 installer keys, 99 cloud-config keys and 98 nested keys.
      These checks cover serialization. Individual modules depend on the target.
- [x] Exercise review, diff and cancellation at 42×16, 60×20, 80×24 and 120×32.
      Check secret masking, template switching, draft recovery and safe writes.
- [x] Stage with `task cli:install DESTDIR="$(mktemp -d)"`. Verify executable
      mode 0755, version, profile listing, Bash completion syntax, template
      validation, environment example generation, creation, readiness and
      NoCloud export from outside the checkout.

## Installer evidence

- [x] During milestone development, boot a disposable Ventoy image in KVM
      with Ubuntu 26.04.1 Desktop amd64 and a synthetic ConfigX template.
      Verify the target user and hostname, detach the installation image,
      authenticate on the installed disk and confirm cloud-init completion.
- [x] Compare the rendered template and exported installer YAML with the
      VM input byte for byte. The VM used automatic template selection.
      A volume configured with `autosel: 0` still needs manual selection.

The separate Canonical pre-validator was skipped because `SUBIQUITY_VALIDATOR`
was unset.

A separate physical USB test installed **Full Ubuntu Desktop 26.04.1**
on an HP EliteDesk 800 G4 SFF using Ventoy with automatic selection.
After installation, SSH confirmed UEFI boot from NVMe, Secure Boot enabled,
the full desktop package, Wi-Fi and the graphical login service. The first
USB boot needed manual attention for Secure Boot. The subsequent Minimal
template with recommended drivers and all updates passed static validation
only. Other hardware and Ubuntu images remain unverified. For broader compatibility claims, run the
[VM matrix](../README.md#disposable-ubuntu-vm-tests) with all four images.
The repository's standard VM runner uses NoCloud and bypasses Ventoy.

## Packaging rehearsal

Use Linux amd64 with Go 1.25+, Task v3, Bash, GNU tar, gzip, coreutils,
Git and Python 3.12+. Start from a clean checkout.

- `task release:preview` writes to `dist/preview-<short-commit>/`.
- `task release:test` exercises packaging in a temporary clone of HEAD.
  It creates local test tags inside the clone and never pushes them.
- `task release:package TAG=v0.1.0` requires the existing tag to resolve
  to HEAD. It checks the embedded revision, executable version and checksums
  and runs smoke tests on the extracted binary. Move any existing output
  aside before repeating a build.

The [release workflow](../.github/workflows/release.yml) accepts a manual
preview run or a version tag push. Manual runs only upload workflow artifacts.
A stable `vX.Y.Z` tag runs the checks and builds two archives and
`SHA256SUMS`. A separate job verifies the remote commit and creates a
**draft** with those three assets. Review the notes and test downloaded
assets before making the draft public. Existing releases are never replaced.

## Before publishing

- [ ] Confirm the release scope and target architectures. Review the
      [compatibility boundaries](../README.md#compatibility-boundaries).
- [ ] Review the license, embedded schemas, dependency notices and source
      distribution. Exclude local configurations, real environment files,
      credentials, disk images and test logs from every archive.
- [x] [Draft notes](releases/v0.1.0.md) covering the action-first CLI, retired commands, new
      `--from`, `--format` and `--image` flags, overwrite protection, local
      `.env` precedence and the limits of deployment checks.
- [ ] Refresh remote refs and tags. Confirm the intended release branch,
      review the candidate diff and check that `v0.1.0` is available.
- [ ] Run `task check` from a clean checkout of the selected commit.
      Record skipped checks and repeat affected VM tests if installer output changes.
- [ ] Create the approved tag on the verified commit. Build from the clean
      tag and confirm `configx version` reports `v0.1.0`. Verify the embedded
      revision matches the tag and the working tree is clean.
- [ ] Package the Linux binary, README, license and applicable notices.
      Produce SHA-256 checksums and verify them against fresh extractions.
      Repeat the staged smoke tests with the extracted executable.

## Publication and follow-up

- [ ] Publish the approved tag, release notes, archives, checksums and
      corresponding source. Verify the remote tag resolves to the intended commit.
- [ ] Download the published artifacts, verify checksums, run the extracted
      binary and confirm the version and built-in profiles. Record results
      and any remaining limitations in the release notes.
