package main

import (
	"log"

	"clipper.local/api/internal/handler"
	sharedConfig "clipper.local/shared/config"
	sharedRabbitMQ "clipper.local/shared/rabbitmq"
	sharedRedis "clipper.local/shared/redis"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/logger"
)

func main() {
	// Initialize configurations
	rabbitURL := sharedConfig.GetEnv("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/")
	redisAddr := sharedConfig.GetEnv("REDIS_ADDR", "localhost:6379")

	// Connect to Redis
	rdbClient, err := sharedRedis.NewClient(redisAddr, "", 0)
	if err != nil {
		log.Fatalf("Failed connecting to Redis: %v", err)
	}

	// Connect to RabbitMQ
	rmqClient, err := sharedRabbitMQ.NewClient(rabbitURL)
	if err != nil {
		log.Fatalf("Failed connecting to RabbitMQ: %v", err)
	}
	defer rmqClient.Close()

	// Setup API App
	app := fiber.New()
	app.Use(logger.New())

	// Handlers
	processHandler := handler.NewProcessHandler(rdbClient, rmqClient)

	// Routes
	app.Get("/health", func(c fiber.Ctx) error {
		return c.SendString("OK")
	})

	api := app.Group("/api")
	api.Post("/process", processHandler.ProcessVideo)
	api.Get("/jobs/:id", processHandler.GetJobStatus)

	log.Println("Starting API service on :3000")
	if err := app.Listen(":3000"); err != nil {
		log.Fatalf("Fiber app error: %v", err)
	}
}
