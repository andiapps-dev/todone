# The public Dockerfile (published as "Dockerfile"; the monorepo keeps its own). Builds the web app and the server
# from this repository alone, for amd64 and arm64:   docker buildx build --platform linux/amd64,linux/arm64 .

FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src
COPY web/package.json web/package-lock.json web/
RUN cd web && npm ci --no-audit --no-fund
COPY web web
COPY static static
RUN cd web && npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/static/app static/app
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /todone .
# The folder files attached to tasks are kept in. It exists in the image, owned by the user the server runs as, so a
# volume mounted on it is writable the first time it is used.
RUN mkdir -p /files/attachments

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=build /todone /todone
COPY --from=build --chown=65532:65532 /files /data
# Set TZ to your own zone to have morning summaries and "today" follow it.
ENV TZ=UTC
USER 65532:65532
EXPOSE 8110
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 CMD ["/todone", "healthcheck"]
ENTRYPOINT ["/todone"]
