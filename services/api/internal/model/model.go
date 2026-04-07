package model

type ProcessRequest struct {
	YouTubeURL string `json:"youtube_url"`
}

type ProcessResponse struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
}
