#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
export PGHOST="$PWD/.local"
data="$PGHOST/data"
mkdir -p -m 700 "$PGHOST"
if [ ! -f "$data/PG_VERSION" ]; then
  initdb -D "$data" -A trust -E UTF8 --locale=C >/dev/null
fi
if ! pg_ctl -D "$data" status >/dev/null; then
  pg_ctl -D "$data" -l "$PGHOST/postgres.log" -o "-k '$PGHOST' -h ''" start
fi
if ! psql -X postgres -Atc "select 1 from pg_database where datname='noduno_dev'" | grep -q 1; then
  createdb noduno_dev
fi
