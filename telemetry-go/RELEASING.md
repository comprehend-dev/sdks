# Release Instructions

Quick reference for releasing a new version of telemetry-go.

## Prerequisites

- All tests pass: `go test ./...`
- Code is committed and pushed to main
- You're on the main branch

## Release Steps

### 1. Choose Version Number

Follow [semantic versioning](https://semver.org/):
- `v0.1.0` - Initial development releases
- `v1.0.0` - First stable release
- `v1.1.0` - Minor version (new features, backward compatible)
- `v1.0.1` - Patch version (bug fixes)
- `v2.0.0` - Major version (breaking changes)

### 2. Create and Push Tag

**Important:** Use the subdirectory prefix `telemetry-go/` because this is in a monorepo.

```bash
# Example: releasing v0.1.0
git tag telemetry-go/v0.1.0
git push origin telemetry-go/v0.1.0
```

### 3. Verify Release

Test that the module can be fetched:

```bash
# In a temporary directory
mkdir /tmp/test-release
cd /tmp/test-release
go mod init test
go get github.com/comprehend-dev/sdks/telemetry-go@telemetry-go/v0.1.0
```

### 4. Check Documentation

Within a few minutes, documentation should appear at:
```
https://pkg.go.dev/github.com/comprehend-dev/sdks/telemetry-go@telemetry-go/v0.1.0
```

You can trigger indexing by visiting that URL.

## Common Commands

```bash
# List all tags for this module
git tag -l "telemetry-go/*"

# Delete a tag (if you made a mistake - do this quickly!)
git tag -d telemetry-go/v0.1.0           # Delete locally
git push origin :refs/tags/telemetry-go/v0.1.0  # Delete remotely

# View commits since last tag
git log telemetry-go/v0.1.0..HEAD --oneline

# View what will be in the next release
git log telemetry-go/v0.1.0..HEAD
```

## Version History Format

Keep track in this file:

```markdown
## telemetry-go/v0.1.0 (2025-01-XX)

### Features
- Initial release
- SQL analyzer with 44 test cases
- WebSocket connection management
- OpenTelemetry span processor
- Full HTTP and database tracing support

### Documentation
- README with installation and usage
- DEVELOPMENT guide
- Example application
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
- Use pre-release versions for testing: `v0.1.0-alpha.1`, `v0.1.0-beta.2`, `v0.1.0-rc.1`
- Major version v2+ requires a different import path (`/v2` suffix)
