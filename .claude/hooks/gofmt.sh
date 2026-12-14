#!/bin/sh
# PostToolUse hook: gofmt every Go file the agent writes or edits, so `gofmt -l .` stays empty.
file=$(jq -r '.tool_input.file_path // empty')
case "$file" in
  *.go) [ -f "$file" ] && gofmt -w "$file" ;;
esac
exit 0
