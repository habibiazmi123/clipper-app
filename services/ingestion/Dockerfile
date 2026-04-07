FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY shared/go /app/shared/go

WORKDIR /app/services/ingestion
COPY services/ingestion/go.mod services/ingestion/go.sum ./
RUN go mod download

COPY services/ingestion ./
RUN go build -o /app/ingestion-binary cmd/main.go

FROM alpine:latest
WORKDIR /app

# Install Python and yt-dlp
RUN apk add --no-cache python3 py3-pip ffmpeg && \
    wget https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp -O /usr/local/bin/yt-dlp && \
    chmod a+rx /usr/local/bin/yt-dlp

COPY --from=builder /app/ingestion-binary .

CMD ["./ingestion-binary"]
