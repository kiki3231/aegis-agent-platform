FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/ingest ./cmd

FROM alpine:3.24
RUN apk add --no-cache ca-certificates wget \
  && adduser -D -H -u 65532 nonroot
COPY --from=build /out/ingest /usr/local/bin/ingest
USER 65532:65532
EXPOSE 9093
ENTRYPOINT ["/usr/local/bin/ingest"]
