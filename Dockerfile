FROM --platform=$BUILDPLATFORM golang:1.25-alpine AS build

ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
	go build -trimpath \
	-ldflags "-s -w -X github.com/openeverest/mcp-server/internal/server.Version=$VERSION" \
	-o /openeverest-mcp ./cmd/openeverest-mcp

FROM --platform=$BUILDPLATFORM alpine:3.22 AS certificates
RUN apk add --no-cache ca-certificates

FROM scratch
COPY --from=certificates /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /openeverest-mcp /usr/local/bin/openeverest-mcp
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/openeverest-mcp"]
