# Development Guide

## Development Setup

1. Create and activate a virtual environment:
```bash
python3 -m venv venv
source venv/bin/activate  # On Windows: venv\Scripts\activate
```

2. Install the package in editable mode with dev dependencies:
```bash
pip install --upgrade pip
pip install -e ".[dev]"
```

3. Run tests:
```bash
pytest
```

## Making a New Release

Follow these steps to release a new version:

### 1. Update Version Number
Edit `pyproject.toml` and update the version:
```toml
[project]
version = "1.0.1"  # increment as needed
```

This is the only place to change it: `__version__`, and the version the SDK
reports to ingestion, are read from the installed package's metadata.

### 2. Run Tests
Reinstall the package, so its metadata has the new version, then ensure all
tests pass:
```bash
source venv/bin/activate
pip install -e ".[dev]"
PYTHONPATH=src pytest
```

### 3. Build Distribution Packages
Clean previous builds and create new ones:
```bash
source venv/bin/activate
pip install build twine wheel "setuptools>=61.0"
rm -rf dist build src/*.egg-info
python -m build --wheel --no-isolation
python -m build --sdist --no-isolation
```

### 4. Upload to PyPI
Upload using twine (requires PyPI API token configured):
```bash
source venv/bin/activate
twine upload dist/*
```

### 5. Verify Release
Check that the package is available:
```bash
# View on PyPI
open https://pypi.org/project/comprehend-telemetry/

# Test installation
pip install comprehend-telemetry==NEW_VERSION
```

### Version Strategy
This package follows [semantic versioning](https://semver.org/):
- **Patch** (1.0.0 → 1.0.1): Bug fixes, small improvements
- **Minor** (1.0.0 → 1.1.0): New features, backward compatible
- **Major** (1.0.0 → 2.0.0): Breaking changes

### Prerequisites for Release
- PyPI account with API token configured in `~/.pypirc`
- Build tools installed: `pip install build twine`
- All tests passing
- Clean working directory (no uncommitted changes recommended)