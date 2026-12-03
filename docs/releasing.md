# Manual releases

Use `gh` manually. There are no release workflows or version files. The release tag
is the only version source; the packager stamps that tag into both executables.
Use **v1.0.0 while the repository is private**. Replace that release's assets for
private test builds instead of incrementing its tag.

From the repository root, check the code and prepare all six platform packages:

```sh
go test -race ./...
go vet ./...
go run ./cmd/igi-release -tag v1.0.0
```

Without `-tag`, the builder uses the tag at the checked-out commit and fails if there
is none. Untagged `go build` binaries report `dev`. The builder creates Windows ZIP
and macOS/Linux tar.gz archives for amd64 and arm64,
with executable permissions, engine, separate installer, skill, documentation, and
checksums. It makes no remote changes. Test the matching native package's installer
using `--home` and `--project` directories inside a temporary test workspace.

After the intended commit is available on GitHub, create a draft using its SHA:

```sh
gh release create v1.0.0 --repo jacoblockett/igotit --target COMMIT_SHA --draft --title v1.0.0 --notes "igi engine, skill, and guided installers."
gh release upload v1.0.0 .build/releases/igotit_v1.0.0_* .build/releases/SHA256SUMS --repo jacoblockett/igotit --clobber
```

In PowerShell, expand the upload file list explicitly:

```powershell
$igiAssets = (Get-ChildItem .build/releases/igotit_v1.0.0_* -File).FullName
gh release upload v1.0.0 @igiAssets .build/releases/SHA256SUMS --repo jacoblockett/igotit --clobber
```

If the release exists, skip creation and replace its assets with the upload command.
Inspect with `gh release view v1.0.0 --repo jacoblockett/igotit`.
Publish deliberately using `gh release edit v1.0.0 --draft=false --repo jacoblockett/igotit`
when the release is ready. Changing repository visibility is a separate action.
Do not push, tag, publish, or change visibility as part of running the local builder.

Installation tests cover native file layouts for all six agents, both scopes,
ownership, fallback/override preservation, manual steps, and removal. Before claiming
live verification for an agent version, also check skill discovery, engine execution,
first-use project initialization, and instruction removal in that actual host. Fixture
tests and cross-compilation alone do not prove that a GUI agent loaded its instructions.
