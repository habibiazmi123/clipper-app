FROM golang:1.25-alpine AS builder

WORKDIR /app

# Copy shared library
COPY shared/go /app/shared/go

# Setup API module
WORKDIR /app/services/api
COPY services/api/go.mod services/api/go.sum ./
RUN go mod download

# Copy the rest
COPY services/api ./
RUN go build -o /app/api-binary cmd/main.go

FROM alpine:latest
WORKDIR /app
COPY --from=builder /app/api-binary .

EXPOSE 3000
CMD ["./api-binary"]
