#!/usr/bin/env bash
set -euo pipefail

if (( $# < 3 )); then
    printf 'usage: bash postgres.sh image schema.sql command [args]\n' >&2
    exit 2
fi
image=$1 schema=$2
shift 2
container="go-lessons-ai-pg-$$"
docker run --rm -d --name "$container" -p 127.0.0.1::5432 \
    -e POSTGRES_USER=course -e POSTGRES_PASSWORD=local-owner "$image" >/dev/null
trap 'docker stop "$container" >/dev/null' EXIT

for attempt in {1..30}; do
    if docker exec "$container" pg_isready -h 127.0.0.1 -U course >/dev/null; then
        break
    fi
    sleep 1
done
address=$(docker port "$container" 5432/tcp)
docker exec -i "$container" psql -qX -v ON_ERROR_STOP=1 -U course <"$schema"
export LAB_DSN="postgres://course:local-owner@$address/course?sslmode=disable"
export COURSE_READ_DSN="postgres://course_reader:local-reader@$address/course?sslmode=disable"
"$@"
