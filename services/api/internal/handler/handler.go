package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"clipper.local/api/internal/model"
	sharedModels "clipper.local/shared/models"
	sharedRabbitMQ "clipper.local/shared/rabbitmq"
	sharedRedis "clipper.local/shared/redis"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type ProcessHandler struct {
	RedisClient *sharedRedis.Client
	RabbitMQ    *sharedRabbitMQ.Client
}

func NewProcessHandler(rdb *sharedRedis.Client, rmq *sharedRabbitMQ.Client) *ProcessHandler {
	return &ProcessHandler{
		RedisClient: rdb,
		RabbitMQ:    rmq,
	}
}

func (h *ProcessHandler) ProcessVideo(c fiber.Ctx) error {
	var req model.ProcessRequest
	if err := c.Bind().Body(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid request body"})
	}
	if req.YouTubeURL == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "youtube_url is required"})
	}

	// Calculate Idempotency Key (SHA256 of URL)
	hash := sha256.Sum256([]byte(req.YouTubeURL))
	hashStr := hex.EncodeToString(hash[:])
	idemKey := "idem:" + hashStr

	ctx := context.Background()

	// Check if already exists in Redis
	existingJobID, err := h.RedisClient.Get(ctx, idemKey)
	if err == nil && existingJobID != "" {
		// Job exists, fetch status
		jobStateStr, _ := h.RedisClient.Get(ctx, "job:"+existingJobID)
		status := "queued"
		if jobStateStr != "" {
			var state sharedModels.JobState
			if json.Unmarshal([]byte(jobStateStr), &state) == nil {
				status = state.Status
			}
		}

		return c.JSON(model.ProcessResponse{
			JobID:  existingJobID,
			Status: status,
		})
	}

	// Generate new Job ID
	jobID := uuid.New().String()

	// Set idempotency key (24h TTL)
	setNX, err := h.RedisClient.SetNX(ctx, idemKey, jobID, 24*time.Hour)
	if err != nil || !setNX {
		// Race condition, handle as if it already exists (simplified to just return 500 for brevity, or retry get)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to lock job"})
	}

	// Set initial job state
	jobState := sharedModels.JobState{
		JobID:     jobID,
		URL:       req.YouTubeURL,
		Status:    "queued",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	stateJSON, _ := json.Marshal(jobState)
	_ = h.RedisClient.Set(ctx, "job:"+jobID, string(stateJSON), 7*24*time.Hour) // 7 days

	// Create Ingest job message
	ingestJob := sharedModels.IngestJob{
		JobID:          jobID,
		YouTubeURL:     req.YouTubeURL,
		IdempotencyKey: hashStr,
		CreatedAt:      time.Now(),
		RetryCount:     0,
	}

	payloadJSON, _ := json.Marshal(ingestJob)

	// Publish to RabbitMQ
	err = h.RabbitMQ.Publish(payloadJSON, "job.ingest")
	if err != nil {
		// Log error, let client retry or implement outbox pattern
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to publish job to queue"})
	}

	return c.JSON(model.ProcessResponse{
		JobID:  jobID,
		Status: "queued",
	})
}

// GetJobStatus returns the current processing state of a given Job ID
func (h *ProcessHandler) GetJobStatus(c fiber.Ctx) error {
	jobID := c.Params("id")
	if jobID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "job id is required"})
	}

	ctx := context.Background()
	stateStr, err := h.RedisClient.Get(ctx, "job:"+jobID)
	if err != nil || stateStr == "" {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "job not found"})
	}

	var state sharedModels.JobState
	if err := json.Unmarshal([]byte(stateStr), &state); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "corrupt job state"})
	}

	return c.JSON(state)
}
