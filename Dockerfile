# syntax=docker/dockerfile:1

# Build stage: Go 1.27 matches the "go 1.27.5" directive in go.mod
# (required by the github.com/faurik/fb2cng/v2 converter module).
# modernc.org/sqlite is pure Go, so CGO stays off and the result is
# a static binary that runs on a bare alpine/scratch image.
FROM golang:1.27-alpine AS build
WORKDIR /src

# Version stamped into the binary via -X main.version (see release workflow).
ARG VERSION=dev

COPY . .
RUN go mod download
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /fb2index .

# Runtime stage.
# The app reads mysql.ini / postgres.ini from its working directory,
# so mount config there when using an external database, e.g.:
#   docker run -v ./postgres/postgres.ini:/data/postgres.ini ...
FROM alpine:3.20
RUN adduser -D -u 10001 fb2index
WORKDIR /data

COPY --from=build /fb2index /fb2index

USER fb2index
EXPOSE 8080

# Flags are passed straight through, e.g.:
#   docker run --rm -p 8080:8080 -v ./books:/data fb2index -r /data
#   docker run --rm -p 8080:8080 -v ./data:/data fb2index -db /data/index.db
# Without -db the metadata database lives in memory and is lost on exit.
ENTRYPOINT ["/fb2index"]