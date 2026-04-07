package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"clipper.local/shared/config"
	"clipper.local/shared/minio"
	"clipper.local/shared/rabbitmq"
	"clipper.local/shared/redis"
	"clipper.local/video-processor/internal/worker"
)

func main() {
	rabbitURL := config.GetEnv("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/")
	redisAddr := config.GetEnv("REDIS_ADDR", "localhost:6379")
	minioEndpoint := config.GetEnv("MINIO_ENDPOINT", "localhost:9000")
	minioAccess := config.GetEnv("MINIO_ACCESS_KEY", "minioadmin")
	minioSecret := config.GetEnv("MINIO_SECRET_KEY", "minioadmin123")

	rdbClient, err := redis.NewClient(redisAddr, "", 0)
	if err != nil {
		log.Fatalf("Failed connecting to Redis: %v", err)
	}

	rmqClient, err := rabbitmq.NewClient(rabbitURL)
	if err != nil {
		log.Fatalf("Failed connecting to RabbitMQ: %v", err)
	}
	defer rmqClient.Close()

	minioClient, err := minio.NewClient(minioEndpoint, minioAccess, minioSecret, false)
	if err != nil {
		log.Fatalf("Failed connecting to MinIO: %v", err)
	}

	// Ensure bucket exists
	err = minioClient.EnsureBucket(context.Background(), "processed")
	if err != nil {
		log.Fatalf("Failed to ensure processed bucket: %v", err)
	}

	svc := worker.NewVideoProcessorWorker(rdbClient, rmqClient, minioClient)

	consumer, err := rabbitmq.SetupConsumer(
		rmqClient.Conn,
		"q.process_video",
		"job.process_video",
		svc.HandleMessage,
	)
	if err != nil {
		log.Fatalf("Failed setting up consumer: %v", err)
	}
	defer consumer.Close()

	// Wait for interrupt signal
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	<-sigs
	log.Println("Shutting down video processor worker")
}
