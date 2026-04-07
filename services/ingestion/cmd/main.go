package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"clipper.local/ingestion/internal/worker"
	sharedConfig "clipper.local/shared/config"
	sharedMinio "clipper.local/shared/minio"
	sharedRabbitMQ "clipper.local/shared/rabbitmq"
	sharedRedis "clipper.local/shared/redis"
)

func main() {
	rabbitURL := sharedConfig.GetEnv("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/")
	redisAddr := sharedConfig.GetEnv("REDIS_ADDR", "localhost:6379")
	minioEndpoint := sharedConfig.GetEnv("MINIO_ENDPOINT", "localhost:9000")
	minioAccess := sharedConfig.GetEnv("MINIO_ACCESS_KEY", "minioadmin")
	minioSecret := sharedConfig.GetEnv("MINIO_SECRET_KEY", "minioadmin123")

	rdbClient, err := sharedRedis.NewClient(redisAddr, "", 0)
	if err != nil {
		log.Fatalf("Failed connecting to Redis: %v", err)
	}

	rmqClient, err := sharedRabbitMQ.NewClient(rabbitURL)
	if err != nil {
		log.Fatalf("Failed connecting to RabbitMQ: %v", err)
	}
	defer rmqClient.Close()

	minioClient, err := sharedMinio.NewClient(minioEndpoint, minioAccess, minioSecret, false)
	if err != nil {
		log.Fatalf("Failed connecting to MinIO: %v", err)
	}

	// Ensure bucket exists
	err = minioClient.EnsureBucket(context.Background(), "raw")
	if err != nil {
		log.Fatalf("Failed to ensure raw bucket: %v", err)
	}

	ingestionWorker := worker.NewIngestionWorker(rdbClient, rmqClient, minioClient)

	consumer, err := sharedRabbitMQ.SetupConsumer(
		rmqClient.Conn,
		"q.ingest",
		"job.ingest",
		ingestionWorker.HandleMessage,
	)
	if err != nil {
		log.Fatalf("Failed setting up consumer: %v", err)
	}
	defer consumer.Close()

	// Wait for interrupt signal
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	<-sigs
	log.Println("Shutting down ingestion worker")
}
