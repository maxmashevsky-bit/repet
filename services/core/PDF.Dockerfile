ARG GO_IMAGE=golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280
ARG ALPINE_IMAGE=alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
FROM ${GO_IMAGE} AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -o /pdf-extractor ./cmd/pdf-extractor

FROM ${ALPINE_IMAGE}
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates poppler-utils font-dejavu && \
    addgroup -g 10001 worker && adduser -D -u 10001 -G worker worker
COPY --from=build /pdf-extractor /usr/local/bin/pdf-extractor
USER 10001:10001
EXPOSE 8092
CMD ["/usr/local/bin/pdf-extractor"]
