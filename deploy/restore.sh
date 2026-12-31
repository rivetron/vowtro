#!/bin/sh
# Replaces the database with a backup, also one from an older version. Usage: ./restore.sh <file> [journal]
# The journal is what the backup container noted since. It brings back later deletions and withdrawn consents.
set -eu
cd "$(dirname "$0")"
file=${1:?give the backup file}
[ -s "$file" ] || { echo "$file is missing or empty" >&2; exit 1; }
journal=${2:-}
if [ -z "$journal" ]; then
  for j in "$(dirname "$file")/vowtro.journal" backups/vowtro.journal; do
    [ ! -s "$j" ] || { journal=$j; break; }
  done
elif [ ! -s "$journal" ]; then
  echo "$journal is missing or empty" >&2; exit 1
fi
if [ "${VOWTRO_YES:-}" != 1 ]; then
  printf 'This replaces everything in the current database. Type "replace" to go on: '
  read -r answer
  [ "$answer" = replace ] || { echo "Nothing was changed."; exit 1; }
fi
umask 077
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dump=$file
if [ "${file%.enc}" != "$file" ]; then
  KEY=$(sed -n 's/^VOWTRO_SECRET_KEY=//p' .env | tail -n 1)
  export KEY
  dump=$work/dump
  openssl enc -d -aes-256-cbc -pbkdf2 -iter 600000 -pass env:KEY -in "$file" -out "$dump" 2> /dev/null ||
    { echo "Cannot open $file. It was made with another VOWTRO_SECRET_KEY, or it is damaged. Nothing was changed." >&2; exit 1; }
fi
docker compose up -d --wait db
# A copy, because the backup container writes to the same file.
[ -z "$journal" ] || cp "$journal" "$work/journal"
# The whole file is read before anything is dropped. Rights are left out: the migrate step gives them again.
echo 'set client_min_messages = warning; drop schema public cascade; create schema public;' > "$work/sql"
docker compose exec -T db pg_restore --no-owner --no-privileges -f - < "$dump" >> "$work/sql" ||
  { echo "Cannot read $file. Nothing was changed." >&2; exit 1; }
# Whatever happens below, the app comes back. Its migrate step brings an older backup up to date.
services=app
[ -z "$(docker compose ps -q backup 2> /dev/null)" ] || services="app backup"
# Two words are two services, so there are no quotes around them.
# shellcheck disable=SC2086
trap 'rm -rf "$work"; docker compose up -d --wait $services' EXIT
# shellcheck disable=SC2086
docker compose stop $services
# One transaction: if anything goes wrong, the current data stays.
docker compose exec -T db psql -qX -o /dev/null -U vowtro -d vowtro -1 -v ON_ERROR_STOP=1 < "$work/sql"
echo "Restored $file"
if [ -n "$journal" ]; then
  docker compose run --rm -T migrate apply-journal - < "$work/journal" ||
    echo "The journal $journal was not applied, so this Vowtro does not know what happened after the backup." >&2
else
  echo "There is no journal, so this Vowtro does not know who was deleted, or took back a consent, after the backup." >&2
fi
