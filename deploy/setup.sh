#!/bin/sh
# Writes .env with new secrets. In an existing one it only adds what a newer version needs.
#   ./setup.sh bridge    also turns on the bridge to databases that only have a Java driver
#   ./setup.sh backup    also turns on a backup every night, in the folder backups
#   ./setup.sh new-key   changes the secret key, for when someone may have seen it. Vowtro stops for a moment
set -eu
cd "$(dirname "$0")"
umask 077
# Adds a profile to the ones that are already on.
profile() {
  on=$(sed -n 's/^COMPOSE_PROFILES=//p' .env | tail -n 1)
  grep -v '^COMPOSE_PROFILES=' .env > .env.part || true
  printf 'COMPOSE_PROFILES=%s\n' "${on:+$on,}$1" >> .env.part
  mv .env.part .env
}
if [ "${1:-}" = backup ]; then
  [ -e .env ] || "./$(basename "$0")" > /dev/null
  mkdir -p backups
  if grep -q '^VOWTRO_BACKUP_USER=.' .env; then
    echo "The backups were already on, so nothing was changed."
  else
    # The files belong to whoever runs this, and not to a user that only exists in the container.
    printf '\nVOWTRO_BACKUP_USER=%s\n' "$(id -u):$(id -g)" >> .env
    profile backup
    echo "Backups are on. Each night there is a new one in the folder backups."
    echo "A copy on this machine alone does not survive the machine. Add VOWTRO_BACKUP_S3_URL to .env, or copy the folder elsewhere."
  fi
  echo "Next: docker compose up -d --wait"
  exit 0
fi
if [ "${1:-}" = bridge ]; then
  [ -e .env ] || "./$(basename "$0")" > /dev/null
  # The bridge runs as its own user, which has to read these. Files with passwords stay with whoever makes them.
  (umask 022 && mkdir -p bridge/drivers bridge/config bridge/data)
  if grep -q '^VOWTRO_BRIDGE_TOKEN=.' .env; then
    echo "The bridge was already on, so nothing was changed."
  else
    profile bridge
    printf '\nVOWTRO_BRIDGE_URL=http://bridge:8095\nVOWTRO_BRIDGE_TOKEN=%s\n' "$(openssl rand -hex 24)" >> .env
    echo "The bridge is on. Put the JDBC driver of your database, a .jar file, into bridge/drivers."
  fi
  echo "Next: docker compose up -d --wait"
  exit 0
fi
if [ "${1:-}" = new-key ]; then
  if [ -e .env.new ]; then
    echo "An earlier change stopped halfway, and .env.new holds the key it made." >&2
    echo "If Vowtro starts with .env, delete .env.new and run this again. If it does not, put .env.new in its place." >&2
    exit 1
  fi
  old=$(sed -n 's/^VOWTRO_SECRET_KEY=//p' .env | tail -n 1)
  [ -n "$old" ] || { echo "There is no key in .env yet. Run ./setup.sh first." >&2; exit 1; }
  # Everything that can fail for want of space or rights comes before the change.
  ./backup.sh
  kept=old-key-$(date +%Y%m%d-%H%M%S).txt
  printf '%s\n' "$old" > "$kept"
  VOWTRO_SECRET_KEY=$(openssl rand -base64 32)
  VOWTRO_OLD_SECRET_KEY=$old
  export VOWTRO_SECRET_KEY VOWTRO_OLD_SECRET_KEY
  sed "s|^VOWTRO_SECRET_KEY=.*|VOWTRO_SECRET_KEY=$VOWTRO_SECRET_KEY|" .env > .env.new
  docker compose stop app backup 2> /dev/null || docker compose stop app
  changed=yes
  docker compose run --rm -T -e VOWTRO_SECRET_KEY -e VOWTRO_OLD_SECRET_KEY app change-key || changed=no
  unset VOWTRO_SECRET_KEY VOWTRO_OLD_SECRET_KEY
  if [ "$changed" = no ]; then
    # Docker can also fail after the change was saved. Vowtro only starts with the key that fits, so that decides.
    if docker compose up -d --wait; then
      rm -f .env.new "$kept"
      echo "Nothing was changed, and Vowtro runs again with the key it had." >&2
    else
      echo "Vowtro does not start. Nothing was thrown away: the new key is in .env.new and the old one in $kept." >&2
      echo "docker compose logs app says why. If the key does not fit, put .env.new in the place of .env." >&2
    fi
    exit 1
  fi
  mv .env.new .env
  docker compose up -d --wait
  # The backups from before need the old key, so there should be one with the new key right away.
  case ",$(sed -n 's/^COMPOSE_PROFILES=//p' .env | tail -n 1)," in *,backup,*) docker compose exec -T backup vowtro backup-now || true ;; esac
  echo "Save the new VOWTRO_SECRET_KEY from .env in your password manager."
  echo "The old one is in $kept. Backups from before now need it. Move it to your password manager too, and delete the file."
  exit 0
fi
if [ -e .env ]; then
  if grep -q '^POSTGRES_APP_PASSWORD=.' .env; then
    echo ".env already exists, so nothing was changed."
  else
    printf '\nPOSTGRES_APP_PASSWORD=%s\n' "$(openssl rand -hex 24)" >> .env
    echo "Added POSTGRES_APP_PASSWORD to .env. Everything else is as it was."
  fi
  exit 0
fi
sed -e "s|^VOWTRO_SECRET_KEY=.*|VOWTRO_SECRET_KEY=$(openssl rand -base64 32)|" \
    -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(openssl rand -hex 24)|" \
    -e "s|^POSTGRES_APP_PASSWORD=.*|POSTGRES_APP_PASSWORD=$(openssl rand -hex 24)|" .env.example > .env
echo "Wrote .env. Save VOWTRO_SECRET_KEY in your password manager."
echo "Next: docker compose up -d --wait && docker compose logs app | grep setup_code"
