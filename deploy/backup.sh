#!/bin/sh
# Saves the database to a file, encrypted with VOWTRO_SECRET_KEY. Usage: ./backup.sh [folder]
set -eu
cd "$(dirname "$0")"
folder=${1:-backups}
KEY=$(sed -n 's/^VOWTRO_SECRET_KEY=//p' .env | tail -n 1)
[ -n "$KEY" ] || { echo "VOWTRO_SECRET_KEY is missing in .env" >&2; exit 1; }
export KEY
umask 077
mkdir -p "$folder"
file="$folder/vowtro-$(date -u +%Y%m%dT%H%M%SZ).dump.enc"
trap 'rm -f "$file.plain" "$file.part"' EXIT
# Two steps and not a pipe, because sh would not notice that the first half of a pipe failed.
docker compose exec -T db pg_dump -U vowtro -Fc vowtro > "$file.plain"
openssl enc -aes-256-cbc -pbkdf2 -iter 600000 -salt -pass env:KEY -in "$file.plain" -out "$file.part"
mv "$file.part" "$file"
echo "$file"
