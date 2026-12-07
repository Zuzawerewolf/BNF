FROM golang:1.26-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY . .
RUN go vet ./... && go test ./...
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/bnf ./cmd/bnf

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/bnf /bnf
USER 1000:1000
ENV DATA_DIR=/data LISTEN=:8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --start-interval=1s --retries=3 CMD ["/bnf", "-healthcheck"]
ENTRYPOINT ["/bnf"]
