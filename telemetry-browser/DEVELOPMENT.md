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
The version lives in two places, which must match:

- `package.json` (and `package-lock.json`): update both with
  ```bash
  npm version 1.0.1 --no-git-tag-version
  ```
- `SDK_VERSION` in `src/WebSocketConnection.ts`, which the SDK sends to
  ingestion when it connects (unlike in the Node.js SDK, it is not read from
  `package.json`):
  ```typescript
  export const SDK_VERSION = '1.0.1';
  ```

A test checks that these agree, so step 2 will catch a missed update.

### 2. Run Tests
Ensure all tests pass (they run under jsdom):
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
open https://www.npmjs.com/package/@comprehend/telemetry-browser

# Test installation
npm install @comprehend/telemetry-browser@NEW_VERSION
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
