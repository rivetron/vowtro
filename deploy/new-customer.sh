#!/bin/sh
# Hosts one more customer on this machine, with their own containers, database and key.
# Usage: ./new-customer.sh <name> <domain> <port>
set -eu
# The files made here hold secrets, so nobody else on this machine may read them, not even for a moment.
umask 077
cd "$(dirname "$0")"
name=${1:?give a short name, such as acme}
domain=${2:?give the domain, such as privacy.acme.com}
port=${3:?give a free local port, such as 8101}
case $name in *[!a-z0-9-]* | -*) echo "the name may use a-z, 0-9 and -" >&2; exit 1 ;; esac
case $port in *[!0-9]*) echo "the port must be a number" >&2; exit 1 ;; esac
case $domain in *[!a-z0-9.-]* | -* | .*) echo "the domain may use a-z, 0-9, dots and -" >&2; exit 1 ;; esac
dir=${VOWTRO_CUSTOMERS:-customers}/$name
[ -e "$dir" ] && { echo "$dir already exists" >&2; exit 1; }
mkdir -p "$dir"
cp compose.yaml .env.example setup.sh backup.sh restore.sh "$dir/"
"$dir/setup.sh" > /dev/null
{
  echo
  echo "COMPOSE_PROJECT_NAME=vowtro-$name"
  echo "VOWTRO_BASE_URL=https://$domain"
  echo "VOWTRO_PORT=$port"
  echo "VOWTRO_TRUST_PROXY=true"
  echo "# Customers must not reach other machines on this network through a connection they set up."
  echo "VOWTRO_ALLOW_PRIVATE_NETWORKS=false"
  [ -z "${VOWTRO_IMAGE:-}" ] || echo "VOWTRO_IMAGE=$VOWTRO_IMAGE"
} > "$dir/.extra"
# Drop the lines being replaced, so each setting appears once.
grep -vE '^VOWTRO_(BASE_URL|PORT|TRUST_PROXY)=' "$dir/.env" > "$dir/.env.new"
cat "$dir/.extra" >> "$dir/.env.new"
mv "$dir/.env.new" "$dir/.env"
rm "$dir/.extra"
echo "Start it:   cd $dir && docker compose up -d --wait"
echo "Caddy line: $domain { reverse_proxy 127.0.0.1:$port }"
