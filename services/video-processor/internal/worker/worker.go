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

type VideoProcessorWorker struct {
	RedisClient *sharedRedis.Client
	RabbitMQ    *sharedRabbitMQ.Client
	MinIO       *sharedMinio.Client
}

func NewVideoProcessorWorker(rdb *sharedRedis.Client, rmq *sharedRabbitMQ.Client, mc *sharedMinio.Client) *VideoProcessorWorker {
	return &VideoProcessorWorker{
		RedisClient: rdb,
		RabbitMQ:    rmq,
		MinIO:       mc,
	}
}

func (w *VideoProcessorWorker) HandleMessage(d rabbitmq.Delivery) rabbitmq.Action {
	var job sharedModels.ProcessVideoJob
	if err := json.Unmarshal(d.Body, &job); err != nil {
		log.Printf("Failed to unmarshal message: %v", err)
		return rabbitmq.NackDiscard
	}

	log.Printf("Processing video crop for clip %s", job.ClipID)
	ctx := context.Background()
	w.updateJobState(ctx, job.JobID, "processing_video")

	tmpDir := os.TempDir()
	clipLocal := filepath.Join(tmpDir, job.ClipID+"_raw.mp4")
	faceDataLocal := filepath.Join(tmpDir, job.ClipID+"_faces.json")
	processedLocal := filepath.Join(tmpDir, job.ClipID+"_processed.mp4")

	defer func() {
		os.Remove(clipLocal)
		os.Remove(faceDataLocal)
		os.Remove(processedLocal)
	}()

	err := w.MinIO.FDownloadObject(ctx, "clips", filepath.Base(job.ClipPath), clipLocal)
	if err != nil {
		log.Printf("Failed to download clip: %v", err)
		return rabbitmq.NackDiscard
	}

	err = w.MinIO.FDownloadObject(ctx, "clips", filepath.Base(job.FaceDataPath), faceDataLocal)
	if err != nil {
		log.Printf("Failed to download face data: %v", err)
		return rabbitmq.NackDiscard
	}

	// Read Face Data
	faceDataBytes, _ := os.ReadFile(faceDataLocal)
	var faceData struct {
		Width    int `json:"width"`
		Height   int `json:"height"`
		FPS      float64 `json:"fps"`
		Tracking []struct {
			Frame     int  `json:"frame"`
			CenterX   int  `json:"center_x"`
			FoundFace bool `json:"found_face"`
		} `json:"tracking"`
	}
	json.Unmarshal(faceDataBytes, &faceData)

	// Build FFmpeg crop filter
	// Target resolution: 608x1080 (9:16 portrait relative to 1920x1080 source heights usually)
	// For simplicity, just use a static crop derived from the median or first found face.
	// Implementing frame-by-frame 'sendcmd' or complex if/lerp expressions in ffmpeg is tedious with raw text.
	// Approach: simplified smart crop -> use the average X position of the face across the clip.
	
	avgX := faceData.Width / 2
	validFrames := 0
	if len(faceData.Tracking) > 0 {
		sum := 0
		for _, t := range faceData.Tracking {
			if t.FoundFace {
				sum += t.CenterX
				validFrames++
			}
		}
		if validFrames > 0 {
			avgX = sum / validFrames
		}
	}

	// target width: 9/16 of height
	targetW := (faceData.Height * 9) / 16
	targetH := faceData.Height
	
	cropX := avgX - (targetW / 2)
	// clamp
	if cropX < 0 { cropX = 0 }
	if cropX+targetW > faceData.Width { cropX = faceData.Width - targetW }

	cropFilter := fmt.Sprintf("crop=%d:%d:%d:0", targetW, targetH, cropX)

	log.Printf("Applying crop filter: %s", cropFilter)

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-i", clipLocal,
		"-vf", cropFilter,
		"-c:v", "libx264",
		"-preset", "fast",
		"-c:a", "copy",
		"-y", processedLocal,
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("FFmpeg crop failed: %v, output: %s", err, string(out))
		w.updateJobState(ctx, job.JobID, "failed")
		return rabbitmq.NackDiscard
	}

	objectName := fmt.Sprintf("%s.mp4", job.ClipID)
	err = w.MinIO.FUploadObject(ctx, "processed", objectName, processedLocal, "video/mp4")
	if err != nil {
		log.Printf("Failed to upload processed clip: %v", err)
		return rabbitmq.NackDiscard
	}

	// Trigger next job: caption renderer
	captionJob := sharedModels.RenderCaptionJob{
		JobID:              job.JobID,
		ClipID:             job.ClipID,
		TranscriptPath:     fmt.Sprintf("transcripts/%s.json", job.JobID), // simplification
		ProcessedVideoPath: fmt.Sprintf("processed/%s", objectName),
		RetryCount:         0,
	}

	payloadBytes, _ := json.Marshal(captionJob)
	err = w.RabbitMQ.Publish(payloadBytes, "job.render_captions")
	if err != nil {
		log.Printf("Failed to publish caption job: %v", err)
	}

	return rabbitmq.Ack
}

func (w *VideoProcessorWorker) updateJobState(ctx context.Context, jobID, status string) {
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
