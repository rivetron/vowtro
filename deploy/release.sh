#!/bin/sh
# Builds a signed release of the commercial edition for customers. Usage, from anywhere:
#   ./release.sh new-key    once: makes the signing key. Commit the release.pub it writes.
#   VOWTRO_LICENCE_KEY=<public licence key> ./release.sh 1.0.0
# A version such as 1.0.0-test.1 is for trying this out: it may hold uncommitted code and take any licence key.
set -eu
cd "$(dirname "$0")"
# Only this file can sign a release. It never belongs in the repo.
key=${VOWTRO_RELEASE_KEY:-$HOME/.config/vowtro/release.key}
pub=${VOWTRO_RELEASE_PUB:-release.pub}
version=${1:?give a version, such as 1.0.0, or new-key}
stop() { echo "$1" >&2; exit 1; }

if [ "$version" = new-key ]; then
  [ ! -e "$key" ] && [ ! -e "$pub" ] || stop "$key or $pub already exists. Customers trust that pair, so nothing was changed."
  umask 077
  mkdir -p "$(dirname "$key")"
  trap 'rm -f "$key.part"' EXIT
  echo "Choose a long passphrase. Every release asks for it."
  openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -aes-256-cbc -out "$key.part"
  openssl pkey -in "$key.part" -pubout -out "$pub"
  chmod 644 "$pub"
  mv "$key.part" "$key"
  echo "Wrote $key and $pub."
  echo "Keep a copy of the first one and its passphrase in your password manager. Without them, customers must be asked to trust a new key."
  exit 0
fi

printf '%s\n' "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-test\.[0-9]+)?' || stop "the version must look like 1.0.0 or 1.0.0-test.1"
[ -f "$key" ] && [ -f "$pub" ] || stop "There is no signing key yet. Run ./release.sh new-key first."
licence=${VOWTRO_LICENCE_KEY:-}
case $version in
  *-test.*) ;;
  *)
    [ -z "$(git status --porcelain)" ] || stop "Commit everything first, so that the release can be built again from its commit."
    [ -n "$licence" ] || stop "Set VOWTRO_LICENCE_KEY to the public licence key. Without it, no plan but the free one works."
    # Anyone can make licences for the demo's key.
    ! grep -qF "\"$licence\"" ../app/internal/licence/*.go || stop "VOWTRO_LICENCE_KEY is the demo's key."
    ! grep -q '^DRAFT' ../app/ui/public/licences/commercial.txt || stop "The commercial licence is still a draft. Have it checked, and take the first line away."
    ;;
esac

name=vowtro-$version
out=releases/$name
[ ! -e "$out" ] && [ ! -e "$out.tar" ] || stop "$out already exists. A version is never built twice."
work=releases/.$name
rm -rf "$work"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/parts"

# The list of parts comes from the finished image, so it holds what is really in there.
syft=anchore/syft:v1.58.0@sha256:1be4f32a53fdf0e20751603b88a26853044648089a017cc5cad7f5778a9fda03
for arch in amd64 arm64; do
  docker buildx build --platform "linux/$arch" --provenance=false --build-arg EDITION=ee --build-arg "VERSION=$version" --build-arg "LICENCE_KEY=$licence" \
    -t "vowtro:$version" --output "type=docker,dest=$work/image-$arch.tar" ../app
  docker run --rm --network none -e SYFT_CHECK_FOR_APP_UPDATE=false -v "$PWD/$work:/release:ro" "$syft" scan -q "docker-archive:/release/image-$arch.tar" \
    --source-name vowtro --source-version "$version" -o spdx-json > "$work/parts/image-$arch.spdx.json"
  # The program prints the licences it holds. Which kind of server it was built for makes no difference to them.
  [ -e "$work/NOTICES.txt" ] || docker run --rm --network none --platform "linux/$arch" "$(docker load -q -i "$work/image-$arch.tar" | sed 's/^Loaded image: //')" notices > "$work/NOTICES.txt"
  gzip -n "$work/image-$arch.tar"
  docker buildx build --platform "linux/$arch" --provenance=false -t "vowtro-bridge:$version" --output "type=docker,dest=$work/bridge-$arch.tar" ../app/bridge
  docker run --rm --network none -e SYFT_CHECK_FOR_APP_UPDATE=false -v "$PWD/$work:/release:ro" "$syft" scan -q "docker-archive:/release/bridge-$arch.tar" \
    --source-name vowtro-bridge --source-version "$version" -o spdx-json > "$work/parts/bridge-$arch.spdx.json"
  gzip -n "$work/bridge-$arch.tar"
  docker buildx build --platform "linux/$arch" --provenance=false --target backup --build-arg EDITION=ee --build-arg "VERSION=$version" \
    -t "vowtro-backup:$version" --output "type=docker,dest=$work/backup-$arch.tar" ../app
  docker run --rm --network none -e SYFT_CHECK_FOR_APP_UPDATE=false -v "$PWD/$work:/release:ro" "$syft" scan -q "docker-archive:/release/backup-$arch.tar" \
    --source-name vowtro-backup --source-version "$version" -o spdx-json > "$work/parts/backup-$arch.spdx.json"
  gzip -n "$work/backup-$arch.tar"
done
# The web pages are packed into the program, where the scan above cannot see what they are made of.
(cd ../app/ui && npm sbom --package-lock-only --omit dev --sbom-format spdx) > "$work/parts/web-pages.spdx.json"

sed -E "s/(vowtro|vowtro-bridge|vowtro-backup):latest/\1:$version/" compose.yaml > "$work/compose.yaml"
cp .env.example setup.sh backup.sh restore.sh verify.sh "$work/"
mkdir "$work/monitoring" && cp monitoring/alerts.yaml "$work/monitoring/"
mkdir "$work/chart" && cp -R chart/Chart.yaml chart/values.yaml chart/templates "$work/chart/"
sed "s/^appVersion: .*/appVersion: \"$version\"/" chart/Chart.yaml > "$work/chart/Chart.yaml"
cp ../app/ui/public/licences/commercial.txt "$work/LICENCE.txt"
cp "$pub" "$work/release.pub"
sed -e "s/{version}/$version/g" -e "s/{commit}/$(git rev-parse --short HEAD)/" release.txt > "$work/README.txt"

(cd "$work" && find . -type f | LC_ALL=C sort | sed 's|^\./||' | while IFS= read -r f; do
  printf '%s  %s\n' "$(openssl dgst -sha256 -r "$f" | cut -d ' ' -f 1)" "$f"
done) > "$work.sums"
mv "$work.sums" "$work/SHA256SUMS"
openssl dgst -sha256 -sign "$key" -out "$work/SHA256SUMS.sig" "$work/SHA256SUMS"
# Checked with the key customers have, so a release signed by another one never leaves here.
./verify.sh "$work" "$pub"
mv "$work" "$out"
# Without these, a Mac adds hidden files that the check refuses, and the name of whoever built it.
COPYFILE_DISABLE=1 tar --no-xattrs --owner root:0 --group root:0 -cf "$out.tar" -C releases "$name"
echo "Send customers $PWD/$out.tar"
