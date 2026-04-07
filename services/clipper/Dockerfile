FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY shared/go /app/shared/go

WORKDIR /app/services/clipper
COPY services/clipper/go.mod services/clipper/go.sum ./
RUN go mod download

COPY services/clipper ./
RUN go build -o /app/clipper-binary cmd/main.go

FROM alpine:latest
WORKDIR /app

# Install ffmpeg
RUN apk add --no-cache ffmpeg

COPY --from=builder /app/clipper-binary .

CMD ["./clipper-binary"]
