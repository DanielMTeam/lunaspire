FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o /main ./src

FROM alpine:latest

RUN apk --no-cache add curl ca-certificates tzdata

WORKDIR /root/

COPY --from=builder /main .

COPY --from=builder /app/public ./public

RUN mkdir -p storage

EXPOSE 8080

CMD ["./main"]