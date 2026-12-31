# Every base image is pinned, so a release is built from exactly what was tested. To see today's: docker buildx imagetools inspect <image>
FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY ui/ ./
RUN npm run build && node notices.mjs > ../internal/web/dist/notices.txt

FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=ui /src/internal/web/dist ./internal/web/dist
# The licences of everything inside go along. This runs here, so it is not built for the target.
RUN go run ./cmd/notices >> internal/web/dist/notices.txt
# Without EDITION, this is the community edition: free software under the AGPL. With EDITION=ee it is the commercial one,
# which is under another licence: see LICENSING.md. That one also takes LICENCE_KEY, the public half from:
# go run -tags ee ./cmd/licence new-pair
ARG VERSION=dev EDITION= LICENCE_KEY= TARGETOS TARGETARCH
RUN case "$EDITION" in ""|ee) ;; *) echo "EDITION is empty or ee, not $EDITION" >&2; exit 1 ;; esac
ENV CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH
RUN go build -tags "$EDITION" -trimpath -ldflags "-s -w -X main.version=$VERSION -X main.licenceKey=$LICENCE_KEY" -o /out/vowtro ./cmd/vowtro \
 && go build -tags "$EDITION" -trimpath -ldflags "-s -w" -o /out/demo ./cmd/demo

# The pretend company, for demos and tests only. Build it with: --target demo
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab AS demo
COPY --from=build /out/demo /demo
EXPOSE 9000
ENTRYPOINT ["/demo"]

# Makes backups, and tries each of them out. It needs Postgres's own programs, which the app does without.
# Build it with: --target backup
FROM postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5 AS backup
COPY --from=build /out/vowtro /usr/local/bin/vowtro
# Its start script needs gosu to change user. We never do, and it brings an old copy of Go along.
RUN rm /usr/local/bin/gosu && install -d -o postgres -g postgres -m 700 /backups
USER postgres
ENTRYPOINT ["vowtro"]
CMD ["backup"]

# What customers get.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/vowtro /vowtro
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=6s --start-period=60s --start-interval=1s CMD ["/vowtro", "healthcheck"]
ENTRYPOINT ["/vowtro"]
