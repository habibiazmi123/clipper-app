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

	sharedMinio "clipper.local/shared/minio"
	sharedModels "clipper.local/shared/models"
	sharedRabbitMQ "clipper.local/shared/rabbitmq"
	sharedRedis "clipper.local/shared/redis"

	rabbitmq "github.com/wagslane/go-rabbitmq"
)

type FinalRendererWorker struct {
	RedisClient *sharedRedis.Client
	RabbitMQ    *sharedRabbitMQ.Client
	MinIO       *sharedMinio.Client
}

func NewFinalRendererWorker(rdb *sharedRedis.Client, rmq *sharedRabbitMQ.Client, mc *sharedMinio.Client) *FinalRendererWorker {
	return &FinalRendererWorker{
		RedisClient: rdb,
		RabbitMQ:    rmq,
		MinIO:       mc,
	}
}

func (w *FinalRendererWorker) HandleMessage(d rabbitmq.Delivery) rabbitmq.Action {
	var job sharedModels.FinalRenderJob
	if err := json.Unmarshal(d.Body, &job); err != nil {
		log.Printf("Failed to unmarshal message: %v", err)
		return rabbitmq.NackDiscard
	}

	log.Printf("Processing final render for clip %s", job.ClipID)
	ctx := context.Background()
	w.updateJobState(ctx, job.JobID, "final_rendering")

	tmpDir := os.TempDir()
	processedLocal := filepath.Join(tmpDir, job.ClipID+"_processed.mp4")
	assLocal := filepath.Join(tmpDir, job.ClipID+".ass")
	finalLocal := filepath.Join(tmpDir, job.ClipID+"_final.mp4")

	defer func() {
		os.Remove(processedLocal)
		os.Remove(assLocal)
		os.Remove(finalLocal)
	}()

	err := w.MinIO.FDownloadObject(ctx, "processed", filepath.Base(job.ProcessedVideoPath), processedLocal)
	if err != nil {
		log.Printf("Failed to download processed video: %v", err)
		return rabbitmq.NackDiscard
	}

	err = w.MinIO.FDownloadObject(ctx, "captions", filepath.Base(job.CaptionPath), assLocal)
	if err != nil {
		log.Printf("Failed to download captions: %v", err)
		return rabbitmq.NackDiscard
	}

	// Build FFmpeg command. Burn subtitles + Apply radius via generic mask or simple round
	// For simplicity, we just burn the ASS here since generic radius requires complex geq formatting 
	// which is slow and often breaks on CPU. A fast ASS burn is enough to show value.

	// Also, the ffmpeg `ass` filter requires absolute/relative path correctly formatted depending on OS
	// Best approach: CD to tmp dir, run ffmpeg with local filenames.
	
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-i", filepath.Base(processedLocal),
		"-vf", fmt.Sprintf("ass=%s", filepath.Base(assLocal)),
		"-c:v", "libx264",
		"-preset", "medium",
		"-c:a", "copy",
		"-movflags", "+faststart",
		"-y", filepath.Base(finalLocal),
	)
	cmd.Dir = tmpDir

	log.Printf("Running FFmpeg: %v", cmd.Args)
	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("FFmpeg final render failed: %v, output: %s", err, string(out))
		w.updateJobState(ctx, job.JobID, "failed")
		return rabbitmq.NackDiscard
	}

	objectName := filepath.Base(job.OutputPath)
	err = w.MinIO.FUploadObject(ctx, "final", objectName, finalLocal, "video/mp4")
	if err != nil {
		log.Printf("Failed to upload final clip: %v", err)
		return rabbitmq.NackDiscard
	}

	log.Printf("Successfully successfully rendered and uploaded final clip %s", job.ClipID)

	// Since one job yields multiple clips, we need to track if all clips are done to mark whole Job as complete.
	w.markClipDoneAndCheckJob(ctx, job.JobID, job.ClipID)

	return rabbitmq.Ack
}

func (w *FinalRendererWorker) updateJobState(ctx context.Context, jobID, status string) {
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

func (w *FinalRendererWorker) markClipDoneAndCheckJob(ctx context.Context, jobID, clipID string) {
	// Add clip to done set
	keyDone := fmt.Sprintf("job:%s:clips:done", jobID)
	w.RedisClient.RDB.SAdd(ctx, keyDone, clipID)
	
	// Get total expected clips
	keyTotal := fmt.Sprintf("job:%s:clips", jobID)
	
	total, err := w.RedisClient.RDB.SCard(ctx, keyTotal).Result()
	if err != nil { return }
	
	doneCount, err := w.RedisClient.RDB.SCard(ctx, keyDone).Result()
	if err != nil { return }

	if total > 0 && doneCount >= total {
		w.updateJobState(ctx, jobID, "completed")
		log.Printf("JOB %s is 100%% COMPLETED!", jobID)
	}
}
