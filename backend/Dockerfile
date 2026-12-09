# Parametrized multi-stage build for any backend service.
# Build with:
#   docker build -f backend/Dockerfile --build-arg SERVICE=auth \
#     --build-arg VERSION=v1.2.3 --build-arg COMMIT=$(git rev-parse --short HEAD) \
#     -t platform/auth backend
#
# VERSION/COMMIT default to "dev"/"unknown" (libs/httpserver's own zero
# values) when omitted, so local `docker build` without these args still
# works -- only .github/workflows/release.yml needs to pass real values.
ARG SERVICE
ARG VERSION=dev
ARG COMMIT=unknown

FROM golang:1.26-alpine AS build
ARG SERVICE
ARG VERSION
ARG COMMIT
WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w \
    -X github.com/bdsplatform/platform/backend/libs/httpserver.Version=${VERSION} \
    -X github.com/bdsplatform/platform/backend/libs/httpserver.Commit=${COMMIT}" \
    -o /out/service ./services/${SERVICE}/cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /
COPY --from=build /out/service /service
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/service"]
