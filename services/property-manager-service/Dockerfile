# syntax=docker/dockerfile:1.7
# Production image for property-manager-service (api, worker, migrate binaries).
# Build context: repository root.
#   docker build -f services/property-manager-service/Dockerfile \
#     --build-arg VERSION=1.0.0 --build-arg COMMIT=$(git rev-parse HEAD) -t property-manager-service .
# Run: /app/api (default) | /app/worker | /app/migrate up
ARG GO_VERSION=1.26.12

FROM golang:${GO_VERSION}-alpine AS build
ENV CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local GOFLAGS=-trimpath
WORKDIR /src
COPY shared/go/go.mod shared/go/go.sum shared/go/
COPY services/property-manager-service/go.mod services/property-manager-service/go.sum services/property-manager-service/
RUN --mount=type=cache,target=/go/pkg/mod cd services/property-manager-service && go mod download
COPY shared/go shared/go
COPY services/property-manager-service services/property-manager-service
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    cd services/property-manager-service && \
    BI=github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/buildinfo && \
    LDFLAGS="-s -w -X ${BI}.Version=${VERSION} -X ${BI}.Commit=${COMMIT} -X ${BI}.BuildTime=${BUILD_TIME}" && \
    go build -ldflags "$LDFLAGS" -o /out/api ./cmd/api && \
    go build -ldflags "$LDFLAGS" -o /out/worker ./cmd/worker && \
    go build -ldflags "$LDFLAGS" -o /out/migrate ./cmd/migrate

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://github.com/CosmicforgeHealthnet/cosmicforge-realestate" \
      org.opencontainers.image.title="property-manager-service"
COPY --from=build /out/ /app/
USER nonroot:nonroot
EXPOSE 8080 8081
HEALTHCHECK --interval=15s --timeout=5s --start-period=15s --retries=3 CMD ["/app/api", "healthcheck"]
# CMD (not ENTRYPOINT) so the same image runs any binary: docker run IMAGE /app/worker
CMD ["/app/api"]
