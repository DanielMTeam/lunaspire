FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o /main ./src

FROM alpine:3.21

RUN apk --no-cache add curl ca-certificates tzdata && \
    adduser -D -u 10001 appuser

WORKDIR /app

COPY --from=builder /main .
COPY --from=builder /app/public ./public

RUN mkdir -p storage public/cache && chown -R appuser:appuser /app

USER appuser

EXPOSE 8080 8081

CMD ["./main"]
