#!/bin/sh
# SessionEnd hook: copy this project's transcripts, subagents included, into the ignored
# .session-logs/raw folder. `go run ./tools/scrublogs` turns them into the publishable agent-logs/.
transcript=$(jq -r '.transcript_path // empty')
[ -n "$transcript" ] || exit 0
src=$(dirname "$transcript")
[ -d "$src" ] || exit 0
dest="$CLAUDE_PROJECT_DIR/.session-logs/raw"
cd "$src" || exit 0
find . -type f \( -name '*.jsonl' -o -name '*.meta.json' \) | while IFS= read -r f; do
  mkdir -p "$dest/$(dirname "$f")" && cp "$f" "$dest/$f"
done
exit 0
