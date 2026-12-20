#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
sh scripts/dev-db.sh
export DATABASE_URL="host='$PWD/.local' dbname=noduno_dev"
go build -o bin/ ./cmd/...
if [ "$(psql -X "$DATABASE_URL" -Atc "select to_regclass('public.users') is null")" = t ] ||
   [ "$(psql -X "$DATABASE_URL" -Atc 'select count(*) from users where admin')" = 0 ]; then
  ./bin/api -create-admin admin
fi
exec ./bin/api
