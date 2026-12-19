#!/usr/bin/env bash
# Run the optional native fixtures together on a hosted Mac.
set -eu
tools="${RUNNER_TEMP:?}/flowcylint-providers"
mkdir -p "$tools"
for name in golangci-lint swiftlint ruff xcodegen; do
  command -v "$name" >/dev/null || brew install "$name"
done
npm install --prefix "$tools" --no-save --ignore-scripts eslint@9.39.4 typescript@5.9.3
export NODE_PATH="$tools/node_modules"
export PATH="$NODE_PATH/.bin:$PATH"
for name in golangci-lint swiftlint ruff xcodegen eslint tsc swiftc python3; do
  command -v "$name"
done
make test
make lint
# Exercise the same archive and installer path that a release will use.
CATALOG="$(bin/flowcylint version | jq -er .catalog)"
TARGET="$(bin/flowcylint version | jq -er .target)"
export CATALOG TARGET
VERSION=0.0.0 GITHUB_SHA="$(git rev-parse HEAD)" python3 -B scripts/release.py package
