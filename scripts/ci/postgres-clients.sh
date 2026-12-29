#!/usr/bin/env bash
# Put pg_dump and pg_restore of the PostgreSQL service container on the PATH
# of the following steps, so that backups use the server's own version.
set -eu
test -n "$POSTGRES_CONTAINER"
tools="$RUNNER_TEMP/provider-postgres"
mkdir -p "$tools"
for client in pg_dump pg_restore; do
  cat > "$tools/$client" <<'SH'
#!/usr/bin/env bash
set -eu
exec docker exec -i -e PGHOST -e PGPORT -e PGUSER -e PGPASSWORD -e PGSSLMODE \
  "$CF_POSTGRES_CONTAINER" "${0##*/}" "$@"
SH
  chmod +x "$tools/$client"
  CF_POSTGRES_CONTAINER="$POSTGRES_CONTAINER" "$tools/$client" --version
done
echo "$tools" >> "$GITHUB_PATH"
echo "CF_POSTGRES_CONTAINER=$POSTGRES_CONTAINER" >> "$GITHUB_ENV"
