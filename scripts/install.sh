#!/usr/bin/env sh
# Build codemagic-mcp and install it to a stable location that MCP clients point at.
#
# The binary a client runs must never be the one you are rebuilding. That matters most on
# Windows, where a running server holds an open handle on its executable, but keeping the
# separation everywhere means one documented workflow instead of two.
#
# Override the destination with CODEMAGIC_MCP_PREFIX.
set -eu

repo="$(cd "$(dirname "$0")/.." && pwd)"
prefix="${CODEMAGIC_MCP_PREFIX:-$HOME/.local/bin}"
target="$prefix/codemagic-mcp"

echo "Building..."
(cd "$repo" && go build -o codemagic-mcp .)

mkdir -p "$prefix"

# Write next to the target and rename: rename is atomic, and it replaces the directory entry
# rather than the running inode, so a client holding the old binary open keeps working.
tmp="$target.new"
cp "$repo/codemagic-mcp" "$tmp"
chmod +x "$tmp"
mv -f "$tmp" "$target"

echo "Installed: $target"
"$target" version
echo
echo "Restart your MCP client to pick this up."
