FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY shared/go /app/shared/go

WORKDIR /app/services/final-renderer
COPY services/final-renderer/go.mod services/final-renderer/go.sum ./
RUN go mod download

COPY services/final-renderer ./
RUN go build -o /app/final-renderer cmd/main.go

FROM alpine:latest
WORKDIR /app

# Install ffmpeg
RUN apk add --no-cache ffmpeg

COPY --from=builder /app/final-renderer .

CMD ["./final-renderer"]
