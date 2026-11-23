FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
RUN go mod tidy && go build -o /out/shop .

FROM alpine:3.22
COPY --from=build /out/shop /usr/local/bin/shop
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/shop"]
