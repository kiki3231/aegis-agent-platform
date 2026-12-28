FROM golang:1.26.12-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/engine ./cmd

FROM alpine:3.24
RUN apk add --no-cache ca-certificates wget \
  && adduser -D -H -u 65532 nonroot
COPY --from=build /out/engine /usr/local/bin/engine
USER 65532:65532
EXPOSE 50051 9091
ENTRYPOINT ["/usr/local/bin/engine"]
