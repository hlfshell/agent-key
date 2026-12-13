#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
if [ "$#" -eq 0 ]; then set -- claude opencode; fi
for agent in "$@"; do
    case "$agent" in
        claude|opencode) ;;
        *) echo "usage: $0 [claude | opencode] ..." >&2; exit 2 ;;
    esac
    image="agent-key-test-$agent"
    docker build --target "$agent" -f tests/agents/Dockerfile -t "$image" .
    docker run --rm --init --network none "$image"
done
