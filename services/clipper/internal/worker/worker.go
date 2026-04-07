package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	sharedModels "clipper.local/shared/models"
	sharedMinio "clipper.local/shared/minio"
	sharedRabbitMQ "clipper.local/shared/rabbitmq"
	sharedRedis "clipper.local/shared/redis"

	rabbitmq "github.com/wagslane/go-rabbitmq"
)

type ClipperWorker struct {
	RedisClient *sharedRedis.Client
	RabbitMQ    *sharedRabbitMQ.Client
	MinIO       *sharedMinio.Client
}

func NewClipperWorker(rdb *sharedRedis.Client, rmq *sharedRabbitMQ.Client, mc *sharedMinio.Client) *ClipperWorker {
	return &ClipperWorker{
		RedisClient: rdb,
		RabbitMQ:    rmq,
		MinIO:       mc,
	}
}

func (w *ClipperWorker) HandleMessage(d rabbitmq.Delivery) rabbitmq.Action {
	var job sharedModels.ClipJob
	if err := json.Unmarshal(d.Body, &job); err != nil {
		log.Printf("Failed to unmarshal message: %v", err)
		return rabbitmq.NackDiscard
	}

	log.Printf("Processing clip job %s for video %s", job.ClipID, job.VideoID)
	ctx := context.Background()
	w.updateJobState(ctx, job.JobID, "clipping")

	tmpDir := os.TempDir()
	rawVideoLocal := filepath.Join(tmpDir, job.VideoID+".mp4")
	clipLocal := filepath.Join(tmpDir, job.ClipID+".mp4")

	defer func() {
		os.Remove(rawVideoLocal)
		os.Remove(clipLocal)
	}()

	// Since raw video might be large, ideally MinIO is fast. We download it.
	err := w.MinIO.FDownloadObject(ctx, "raw", filepath.Base(job.RawVideoPath), rawVideoLocal)
	if err != nil {
		log.Printf("Failed to download raw video: %v", err)
		return rabbitmq.NackDiscard
	}

	// Calculate duration
	duration := fmt.Sprintf("%f", job.EndTime-job.StartTime)
	startTime := fmt.Sprintf("%f", job.StartTime)

	// Build FFmpeg command to cut the video accurately
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-i", rawVideoLocal,
		"-ss", startTime,
		"-t", duration,
		"-c:v", "libx264",
		"-c:a", "aac",
		"-avoid_negative_ts", "make_zero",
		"-y", clipLocal,
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("FFmpeg failed: %v, output: %s", err, string(out))
		w.updateJobState(ctx, job.JobID, "failed")
		return rabbitmq.NackDiscard
	}

	objectName := fmt.Sprintf("%s.mp4", job.ClipID)
	err = w.MinIO.FUploadObject(ctx, "clips", objectName, clipLocal, "video/mp4")
	if err != nil {
		log.Printf("Failed to upload clip: %v", err)
		return rabbitmq.NackDiscard
	}

	log.Printf("Successfully created and uploaded clip %s", job.ClipID)

	// Publish to Face Detection Face Queue
	faceJob := sharedModels.FaceDetectionJob{
		JobID:      job.JobID,
		ClipID:     job.ClipID,
		ClipPath:   fmt.Sprintf("clips/%s", objectName),
		StartTime:  job.StartTime,
		EndTime:    job.EndTime,
		RetryCount: 0,
	}
	payloadBytes, _ := json.Marshal(faceJob)
	
	err = w.RabbitMQ.Publish(payloadBytes, "job.detect_faces")
	if err != nil {
		log.Printf("Failed to publish face detection job: %v", err)
	}

	return rabbitmq.Ack
}

func (w *ClipperWorker) updateJobState(ctx context.Context, jobID, status string) {
	stateStr, _ := w.RedisClient.Get(ctx, "job:"+jobID)
	if stateStr != "" {
		var state sharedModels.JobState
		if json.Unmarshal([]byte(stateStr), &state) == nil {
			state.Status = status
			state.UpdatedAt = time.Now()
			newStr, _ := json.Marshal(state)
			_ = w.RedisClient.Set(ctx, "job:"+jobID, string(newStr), 7*24*time.Hour)
		}
	}
}
