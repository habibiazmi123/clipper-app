FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY shared/go /app/shared/go

WORKDIR /app/services/video-processor
COPY services/video-processor/go.mod services/video-processor/go.sum ./
RUN go mod download

COPY services/video-processor ./
RUN go build -o /app/video-processor cmd/main.go

FROM alpine:latest
WORKDIR /app

# Install ffmpeg
RUN apk add --no-cache ffmpeg

COPY --from=builder /app/video-processor .

CMD ["./video-processor"]
