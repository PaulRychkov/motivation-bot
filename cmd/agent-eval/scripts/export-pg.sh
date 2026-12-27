set -eu
ulimit -v 1000000
container=${1:-bot-postgres}
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

query() {
  echo "$1" | timeout 180 sudo -n docker exec -i "$container" sh -c 'PGOPTIONS="-c default_transaction_read_only=on -c timezone=UTC" psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At -v ON_ERROR_STOP=1'
}

query "select table_name from information_schema.tables where table_schema='public' and table_type='BASE TABLE' and table_name<>'schema_migrations' order by 1" > "$out/tables"
query "select table_name || ' ' || column_name || ' ' || udt_name from information_schema.columns where table_schema='public' order by table_name, ordinal_position" > "$out/columns"

for table in $(cat "$out/tables"); do
  if [ "$table" = attachments ]; then
    query "select row_to_json(x) from (select id, chat_id, mime, case when mime like 'image/%' then body else ''::bytea end as body, thumb, created_at from attachments) x" > "$out/$table.jsonl"
  else
    query "select row_to_json(x) from $table x" > "$out/$table.jsonl"
  fi
done

tar -C "$out" -czf - .
