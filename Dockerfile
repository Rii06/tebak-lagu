FROM golang:1.23-alpine AS builder
WORKDIR /app

COPY go.mod ./
COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /tebak-lagu .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app

COPY --from=builder /tebak-lagu /app/tebak-lagu

ENV PORT=8080
EXPOSE 8080

ENTRYPOINT ["/app/tebak-lagu"]
