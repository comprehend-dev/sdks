# Release Instructions

Quick reference for releasing a new version of telemetry-go.

## Prerequisites

- All tests pass: `go test ./...`
- Code is committed and pushed to main
- You're on the main branch

## Release Steps

### 1. Choose Version Number

Follow [semantic versioning](https://semver.org/):
- `v1.0.1` - Patch version (bug fixes)
- `v1.1.0` - Minor version (new features, backward compatible)
- `v2.0.0` - Major version (breaking changes; needs a new import path, see Notes)

### 2. Create and Push Tag

**Important:** Use the subdirectory prefix `telemetry-go/` because this is in a monorepo.

```bash
# Example: releasing v1.0.1
git tag telemetry-go/v1.0.1
git push origin telemetry-go/v1.0.1
```

### 3. Verify Release

The tag carries the `telemetry-go/` prefix, but the module version does not: request `v1.0.1`, not `telemetry-go/v1.0.1`.

Test that the module can be fetched:

```bash
# In a temporary directory
mkdir /tmp/test-release
cd /tmp/test-release
go mod init test
go get github.com/comprehend-dev/sdks/telemetry-go@v1.0.1
```

### 4. Check the pkg.go.dev Page

Within a few minutes, the module should appear at:
```
https://pkg.go.dev/github.com/comprehend-dev/sdks/telemetry-go@v1.0.1
```

You can trigger indexing by visiting that URL. pkg.go.dev only displays the API documentation of
modules under licenses it recognizes as redistributable, which does not include the Business
Source License, so expect the page to say the documentation is not displayed; the README on
GitHub is the documentation users see.

## Common Commands

```bash
# List all tags for this module
git tag -l "telemetry-go/*"

# Delete a tag (if you made a mistake - do this quickly!)
git tag -d telemetry-go/v1.0.1           # Delete locally
git push origin :refs/tags/telemetry-go/v1.0.1  # Delete remotely

# View commits since last tag
git log telemetry-go/v1.0.1..HEAD --oneline

# View what will be in the next release
git log telemetry-go/v1.0.1..HEAD
```

## Troubleshooting

### "module not found" error
- Verify tag exists: `git tag -l "telemetry-go/*"`
- Verify tag is pushed: `git ls-remote --tags origin`
- Wait a few minutes for Go proxy to cache it

### Wrong version shows up
- Make sure you pushed the tag: `git push origin telemetry-go/vX.Y.Z`
- Check you're using the right tag format (with subdirectory prefix)

### Need to fix a release
- If no one has fetched it yet (within ~5 minutes), you can delete and recreate
- Otherwise, create a new patch version (e.g., v0.1.1)
- Never modify an existing tag that people might have fetched

## Notes

- The Go module proxy caches forever, so be careful with tags
- Use pre-release versions for testing: `v1.1.0-rc.1`
- Major version v2+ requires a different import path (`/v2` suffix)
