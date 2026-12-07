FROM golang:1.25-alpine AS build
WORKDIR /src
COPY *.go ./
RUN go build -o /portfolios main.go docs.go
FROM alpine:3.22
COPY --from=build /portfolios /portfolios
USER 65534:65534
ENTRYPOINT ["/portfolios"]
