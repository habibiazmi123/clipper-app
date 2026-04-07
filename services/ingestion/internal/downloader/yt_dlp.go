package downloader

import (
	"context"
	"fmt"
	"log"
	"os/exec"
)

type YTDLPDownloader struct {
	BinaryPath string
}

func NewYTDLPDownloader() *YTDLPDownloader {
	return &YTDLPDownloader{
		BinaryPath: "yt-dlp", // Assumes it's in the PATH
	}
}

func (d *YTDLPDownloader) DownloadContext(ctx context.Context, url string, outputTemplate string) error {
	// e.g. yt-dlp -f "bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]" -o "raw/%(id)s.%(ext)s" https://youtube.com/...
	
	// We want mp4 output format
	args := []string{
		"-f", "best[ext=mp4]", // Keep it simple and relatively small for processing
		"-o", outputTemplate,
		url,
	}

	cmd := exec.CommandContext(ctx, d.BinaryPath, args...)
	
	output, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("yt-dlp error output: %s", string(output))
		return fmt.Errorf("failed to download video: %w", err)
	}

	log.Printf("Successfully downloaded video from %s", url)
	return nil
}
