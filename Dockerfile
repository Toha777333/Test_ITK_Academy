FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /wallet-service ./cmd

FROM alpine:3.21

WORKDIR /app

COPY --from=builder /wallet-service /app/wallet-service
COPY config.env /app/config.env

EXPOSE 8080

CMD ["/app/wallet-service"]
