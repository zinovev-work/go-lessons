#!/usr/bin/env bash
set -euo pipefail

case "${1:-}" in
    marketplace) batch=price-17; first=12500; second=7100; revised=7300 ;;
    investor) batch=broker-17; first=45000; second=12000; revised=12500 ;;
    *) printf 'usage: bash demo.sh marketplace|investor\n' >&2; exit 2 ;;
esac

container="go-lessons-ai10a-$$"
docker run --rm -d --name "$container" -p 127.0.0.1::5432 \
    -e POSTGRES_USER=lab -e POSTGRES_PASSWORD=lab postgres:17 >/dev/null
trap 'docker stop "$container" >/dev/null' EXIT

for attempt in {1..30}; do
    if docker exec "$container" pg_isready -h 127.0.0.1 -U lab >/dev/null; then
        break
    fi
    sleep 1
done
address=$(docker port "$container" 5432/tcp)
export IMPORT_DSN="postgres://lab:lab@$address/lab?sslmode=disable"

sql() {
    docker exec -i "$container" psql -X -qAt -v ON_ERROR_STOP=1 -U lab "$@"
}

expect() {
    local label=$1 expected=$2 actual=$3
    printf '%s: %s\n' "$label" "$actual"
    if [[ "$actual" != "$expected" ]]; then
        printf 'expected: %s\n' "$expected" >&2
        return 1
    fi
}

state() {
    sql -v batch="$batch" <<'SQL'
SELECT count(*) || ',' || coalesce(sum(amount), 0)
FROM ledger WHERE batch_id = :'batch';
SQL
}

submit() {
    sql -v batch="$batch" -v first="$first" -v second="$second" <<'SQL'
INSERT INTO import_line (batch_id, line_no, revision, amount)
VALUES (:'batch', 1, 1, :first), (:'batch', 2, 1, :second)
ON CONFLICT (batch_id, line_no) DO NOTHING;
SQL
}

approve() {
    sql -v batch="$batch" -v line="$1" -v revision="$2" <<'SQL'
INSERT INTO review_decision (batch_id, line_no, revision, reviewer)
SELECT batch_id, line_no, revision, 'operator'
FROM import_line
WHERE batch_id = :'batch' AND line_no = :line AND revision = :revision
ON CONFLICT (batch_id, line_no, revision) DO NOTHING;
SQL
}

sql <schema.sql
submit
approve 1 1
expect 'до проверки, запуск 1' 'line=2 result=waiting' "$(./worker "$batch" 2)"
expect 'до проверки, запуск 2' 'line=2 result=waiting' "$(./worker "$batch" 2)"

status=0
./worker -stop-after-commit "$batch" 1 || status=$?
expect 'код выхода' 75 "$status"
expect 'журнал до подтверждения доставки' "1,$first" "$(state)"
ack_before=$(sql -v batch="$batch" <<'SQL'
SELECT acknowledged FROM import_line WHERE batch_id = :'batch' AND line_no = 1;
SQL
)
expect 'подтверждение доставки до возобновления' f "$ack_before"
./worker "$batch" 1
expect 'журнал после восстановления' "1,$first" "$(state)"
approve 2 1

sql -v batch="$batch" -v revised="$revised" <<'SQL'
UPDATE import_line
SET revision = revision + 1, amount = :revised
WHERE batch_id = :'batch' AND line_no = 2 AND posted_revision IS NULL;
SQL
expect 'после изменения согласованной строки' 'line=2 result=waiting' "$(./worker "$batch" 2)"
approve 2 2
./worker "$batch" 2
submit
./worker "$batch" 1
./worker "$batch" 2
expect 'итог журнала' "2,$((first + revised))" "$(state)"

reviews=$(sql -v batch="$batch" <<'SQL'
SELECT string_agg(line_no || '@' || revision, ',' ORDER BY line_no, revision)
FROM review_decision WHERE batch_id = :'batch';
SQL
)
expect 'сохранённые решения' '1@1,2@1,2@2' "$reviews"

entries=$(sql -v batch="$batch" <<'SQL'
SELECT ledger.line_no, ledger.revision, ledger.amount, import_line.acknowledged
FROM ledger JOIN import_line USING (batch_id, line_no)
WHERE ledger.batch_id = :'batch'
ORDER BY ledger.line_no;
SQL
)
expected=$(printf '1|1|%s|t\n2|2|%s|t' "$first" "$revised")
expect 'строка|редакция|копейки|ack' "$expected" "$entries"
