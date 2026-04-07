package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"clipper.local/ingestion/internal/downloader"
	sharedModels "clipper.local/shared/models"
	sharedMinio "clipper.local/shared/minio"
	sharedRabbitMQ "clipper.local/shared/rabbitmq"
	sharedRedis "clipper.local/shared/redis"

	rabbitmq "github.com/wagslane/go-rabbitmq"
)

type IngestionWorker struct {
	RedisClient *sharedRedis.Client
	RabbitMQ    *sharedRabbitMQ.Client
	MinIO       *sharedMinio.Client
	Downloader  *downloader.YTDLPDownloader
}

func NewIngestionWorker(rdb *sharedRedis.Client, rmq *sharedRabbitMQ.Client, mc *sharedMinio.Client) *IngestionWorker {
	return &IngestionWorker{
		RedisClient: rdb,
		RabbitMQ:    rmq,
		MinIO:       mc,
		Downloader:  downloader.NewYTDLPDownloader(),
	}
}

func (w *IngestionWorker) HandleMessage(d rabbitmq.Delivery) rabbitmq.Action {
	var job sharedModels.IngestJob
	if err := json.Unmarshal(d.Body, &job); err != nil {
		log.Printf("Failed to unmarshal message: %v", err)
		return rabbitmq.NackDiscard
	}

	log.Printf("Processing ingestion job: %s for URL: %s", job.JobID, job.YouTubeURL)

	ctx := context.Background()

	// Update Job State
	w.updateJobState(ctx, job.JobID, "ingesting")

	// Create temp dir
	tmpDir := os.TempDir()
	outTemplate := filepath.Join(tmpDir, job.JobID+".mp4")

	// Download Video
	err := w.Downloader.DownloadContext(ctx, job.YouTubeURL, outTemplate)
	if err != nil {
		log.Printf("Download failed: %v", err)
		w.updateJobState(ctx, job.JobID, "failed")
		// Could implement retry logic based on job.RetryCount
		return rabbitmq.NackDiscard // To DLQ based on args
	}

	defer os.Remove(outTemplate) // Cleanup

	// Upload to MinIO
	objectName := fmt.Sprintf("%s.mp4", job.JobID)
	err = w.MinIO.FUploadObject(ctx, "raw", objectName, outTemplate, "video/mp4")
	if err != nil {
		log.Printf("MinIO upload failed: %v", err)
		w.updateJobState(ctx, job.JobID, "failed")
		return rabbitmq.NackDiscard
	}

	// Update Job State
	w.updateJobState(ctx, job.JobID, "ingested")

	// Publish to Transcribe Queue
	transcribeJob := sharedModels.TranscribeJob{
		JobID:        job.JobID,
		VideoID:      job.JobID, // Using JobID as VideoID for simplicity
		RawVideoPath: fmt.Sprintf("raw/%s", objectName),
		RetryCount:   0,
	}

	transcribeBytes, _ := json.Marshal(transcribeJob)
	err = w.RabbitMQ.Publish(transcribeBytes, "job.transcribe")
	if err != nil {
		log.Printf("Failed to publish transcribe job: %v", err)
		return rabbitmq.NackDiscard
	}

	log.Printf("Successfully ingested and queued transcription for job %s", job.JobID)
	return rabbitmq.Ack
}

func (w *IngestionWorker) updateJobState(ctx context.Context, jobID, status string) {
	stateStr, err := w.RedisClient.Get(ctx, "job:"+jobID)
	if err != nil || stateStr == "" {
		return
	}
	var state sharedModels.JobState
	if err := json.Unmarshal([]byte(stateStr), &state); err == nil {
		state.Status = status
		state.UpdatedAt = time.Now()
		newStr, _ := json.Marshal(state)
		_ = w.RedisClient.Set(ctx, "job:"+jobID, string(newStr), 7*24*time.Hour)
	}
}
