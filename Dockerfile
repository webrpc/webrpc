# -----------------------------------------------------------------
# Builder
# -----------------------------------------------------------------
FROM golang:1.27-alpine3.24 AS builder
ARG VERSION

RUN apk add --update git

ADD ./ /src

WORKDIR /src
ENV CGO_ENABLED=0
RUN go build -ldflags="-s -w -X github.com/webrpc/webrpc.VERSION=${VERSION}" -o /usr/bin/webrpc-gen ./cmd/webrpc-gen

# -----------------------------------------------------------------
# Runner
# -----------------------------------------------------------------
FROM alpine:3.24

ENV TZ=UTC

RUN apk add --no-cache --update ca-certificates

# The golang target formats its output with goimports, which runs `go env`.
# It resolves standard library imports from a table built into webrpc-gen, so
# the go command alone is enough; the rest of the toolchain is not needed.
COPY --from=builder /usr/local/go/bin/go /usr/local/go/bin/go
COPY --from=builder /usr/local/go/go.env /usr/local/go/go.env
ENV GOROOT=/usr/local/go PATH=/usr/local/go/bin:$PATH

COPY --from=builder /usr/bin/webrpc-gen /usr/bin/

ENTRYPOINT ["/usr/bin/webrpc-gen"]
