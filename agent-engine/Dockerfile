FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/engine ./cmd

FROM alpine:3.20
RUN apk add --no-cache ca-certificates wget
COPY --from=build /out/engine /usr/local/bin/engine
EXPOSE 50051 9091
ENTRYPOINT ["/usr/local/bin/engine"]
