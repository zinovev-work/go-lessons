FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum *.go ./
COPY gen ./gen
RUN go mod download && CGO_ENABLED=0 go build -o /out/trace-shop .
FROM alpine:3.22
COPY --from=build /out/trace-shop /usr/local/bin/trace-shop
USER 65534:65534
ENTRYPOINT ["/usr/local/bin/trace-shop"]
