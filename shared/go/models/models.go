package models

import "time"

// IngestJob represents the initial request to download a video
type IngestJob struct {
	JobID          string    `json:"job_id"`
	YouTubeURL     string    `json:"youtube_url"`
	IdempotencyKey string    `json:"idempotency_key"`
	CreatedAt      time.Time `json:"created_at"`
	RetryCount     int       `json:"retry_count"`
}

// TranscribeJob represents a job to transcribe a downloaded video
type TranscribeJob struct {
	JobID        string `json:"job_id"`
	VideoID      string `json:"video_id"`
	RawVideoPath string `json:"raw_video_path"`
	RetryCount   int    `json:"retry_count"`
}

// HookDetectionJob represents a job to find viral hooks in a transcript
type HookDetectionJob struct {
	JobID          string `json:"job_id"`
	VideoID        string `json:"video_id"`
	TranscriptPath string `json:"transcript_path"`
	RetryCount     int    `json:"retry_count"`
}

// ClipJob represents a job to cut a specific segment of the video
type ClipJob struct {
	JobID          string  `json:"job_id"`
	VideoID        string  `json:"video_id"`
	ClipID         string  `json:"clip_id"`
	StartTime      float64 `json:"start_time"`
	EndTime        float64 `json:"end_time"`
	RawVideoPath   string  `json:"raw_video_path"`
	TranscriptPath string  `json:"transcript_path"`
	HookScore      float64 `json:"hook_score"`
	RetryCount     int     `json:"retry_count"`
}

// FaceDetectionJob represents a job to trace faces in a clip
type FaceDetectionJob struct {
	JobID      string  `json:"job_id"`
	ClipID     string  `json:"clip_id"`
	ClipPath   string  `json:"clip_path"`
	StartTime  float64 `json:"start_time"`
	EndTime    float64 `json:"end_time"`
	RetryCount int     `json:"retry_count"`
}

// ProcessVideoJob represents a job to crop and format the clip
type ProcessVideoJob struct {
	JobID        string  `json:"job_id"`
	ClipID       string  `json:"clip_id"`
	ClipPath     string  `json:"clip_path"`
	FaceDataPath string  `json:"face_data_path"`
	StartTime    float64 `json:"start_time"`
	EndTime      float64 `json:"end_time"`
	RetryCount   int     `json:"retry_count"`
}

// RenderCaptionJob represents a job to generate subtitles
type RenderCaptionJob struct {
	JobID              string  `json:"job_id"`
	ClipID             string  `json:"clip_id"`
	TranscriptPath     string  `json:"transcript_path"`
	ProcessedVideoPath string  `json:"processed_video_path"`
	StartTime          float64 `json:"start_time"`
	EndTime            float64 `json:"end_time"`
	RetryCount         int     `json:"retry_count"`
}

// FinalRenderJob represents the final step to merge video and subtitles
type FinalRenderJob struct {
	JobID              string  `json:"job_id"`
	ClipID             string  `json:"clip_id"`
	ProcessedVideoPath string  `json:"processed_video_path"`
	CaptionPath        string  `json:"caption_path"`
	OutputPath         string  `json:"output_path"`
	StartTime          float64 `json:"start_time"`
	EndTime            float64 `json:"end_time"`
	RetryCount         int     `json:"retry_count"`
}

// JobState represents the overall state of the job saved to Redis
type JobState struct {
	JobID     string    `json:"job_id"`
	URL       string    `json:"url"`
	Status    string    `json:"status"` // queued, ingesting, transcribed, completed, failed
	Clips     []string  `json:"clips"` // List of ClipIDs
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
