# -----------------------------------------------------------------
# Builder
# -----------------------------------------------------------------
FROM golang:1.25-alpine3.22 as builder
ARG VERSION

RUN apk add --update git

ADD ./ /src

WORKDIR /src
ENV CGO_ENABLED=0
RUN go build -ldflags="-s -w -X github.com/webrpc/webrpc.VERSION=${VERSION}" -o /usr/bin/webrpc-gen ./cmd/webrpc-gen

# -----------------------------------------------------------------
# Runner
# -----------------------------------------------------------------
# The golang target formats its output with goimports, which runs the go
# command, so the runner needs Go.
FROM golang:1.25-alpine3.22

ENV TZ=UTC

RUN apk add --no-cache --update ca-certificates

COPY --from=builder /usr/bin/webrpc-gen /usr/bin/

ENTRYPOINT ["/usr/bin/webrpc-gen"]
