FROM golang:1.26-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY . .
# -short pula só as checagens de tempo (o CI confere): na máquina de produção o build divide a
# CPU com o site no ar, e um teste de velocidade não pode barrar o deploy.
RUN go vet ./... && go test -short ./...
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /out/bnf ./cmd/bnf

# Alpine em vez de scratch por causa do ffmpeg: o Discord só toca vídeo anexado, e o anexo de bot
# tem limite de 10 MB; a bot faz a cópia que cabe (internal/bot/dcvideo.go).
FROM alpine:3.22
RUN apk add --no-cache ca-certificates ffmpeg
COPY --from=build /out/bnf /bnf
USER 1000:1000
ENV DATA_DIR=/data LISTEN=:8080
# --start-interval fica no docker run (deploy.sh): o Docker 20 da krystal não conhece a opção.
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --retries=3 CMD ["/bnf", "-healthcheck"]
ENTRYPOINT ["/bnf"]
