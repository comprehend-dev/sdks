# Development Guide

## Development Setup

1. Install dependencies:
```bash
npm install
```

2. Run tests:
```bash
npm test
```

3. Build the package:
```bash
npm run build
```

## Making a New Release

Follow these steps to release a new version:

### 1. Update Version Number
Edit `package.json` and update the version:
```json
{
  "version": "1.0.1"
}
```

### 2. Run Tests
Ensure all tests pass:
```bash
npm test
```

### 3. Build Distribution Package
Build the TypeScript files:
```bash
npm run build
```

### 4. Publish to npm
Publish the package (requires npm authentication):
```bash
npm publish
```

### 5. Verify Release
Check that the package is available:
```bash
# View on npm
open https://www.npmjs.com/package/@comprehend/telemetry-node

# Test installation
npm install @comprehend/telemetry-node@NEW_VERSION
```

### Version Strategy
This package follows [semantic versioning](https://semver.org/):
- **Patch** (1.0.0 → 1.0.1): Bug fixes, small improvements
- **Minor** (1.0.0 → 1.1.0): New features, backward compatible
- **Major** (1.0.0 → 2.0.0): Breaking changes

### Prerequisites for Release
- npm account with publish access to @comprehend scope
- Authenticated with npm (`npm login`)
- All tests passing
- Clean working directory (no uncommitted changes recommended)
