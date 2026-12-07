#!/usr/bin/env bash
set -euo pipefail

if (( $# != 2 )); then
    printf 'usage: bash render.sh marketplace|investor output-directory\n' >&2
    exit 2
fi
project=$1
output=$2
mkdir -p "$output"
container=$(docker create go-lessons-ai12-ocr:bookworm "$project")
trap 'docker rm "$container" >/dev/null' EXIT
docker start -a "$container"
docker cp "$container:/out/." "$output"
