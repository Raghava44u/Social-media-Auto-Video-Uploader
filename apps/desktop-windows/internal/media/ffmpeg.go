package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// VideoProbeInfo holds validated container, codec, duration, and resolution metadata.
type VideoProbeInfo struct {
	DurationSeconds float64
	Width           int
	Height          int
	Resolution      string
	AspectRatio     string
	FPS             float64
	VideoCodec      string
	AudioCodec      string
	HasAudio        bool
}

// ProbeVideo runs ffprobe using safe argument passing (never shell interpolation).
func ProbeVideo(ctx context.Context, ffprobePath, videoPath string) (*VideoProbeInfo, error) {
	if ffprobePath == "" {
		ffprobePath = "ffprobe"
	}
	cleanPath := filepath.Clean(videoPath)
	cmd := exec.CommandContext(ctx, ffprobePath,
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		cleanPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffprobe failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}

	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType    string `json:"codec_type"`
			CodecName    string `json:"codec_name"`
			Width        int    `json:"width"`
			Height       int    `json:"height"`
			AvgFrameRate string `json:"avg_frame_rate"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		return nil, err
	}

	dur, _ := strconv.ParseFloat(parsed.Format.Duration, 64)
	info := &VideoProbeInfo{DurationSeconds: dur}
	for _, s := range parsed.Streams {
		switch s.CodecType {
		case "video":
			if info.VideoCodec == "" {
				info.VideoCodec = s.CodecName
				info.Width = s.Width
				info.Height = s.Height
				info.Resolution = fmt.Sprintf("%dx%d", s.Width, s.Height)
				if s.Height > 0 {
					ratio := float64(s.Width) / float64(s.Height)
					if ratio < 0.8 {
						info.AspectRatio = "9:16"
					} else if ratio > 1.2 {
						info.AspectRatio = "16:9"
					} else {
						info.AspectRatio = "1:1"
					}
				}
				info.FPS = parseFPS(s.AvgFrameRate)
			}
		case "audio":
			info.HasAudio = true
			if info.AudioCodec == "" {
				info.AudioCodec = s.CodecName
			}
		}
	}
	if info.VideoCodec == "" || info.DurationSeconds <= 0 {
		return nil, errors.New("invalid or corrupted video stream")
	}
	return info, nil
}

func parseFPS(rate string) float64 {
	parts := strings.Split(rate, "/")
	if len(parts) == 2 {
		num, _ := strconv.ParseFloat(parts[0], 64)
		den, _ := strconv.ParseFloat(parts[1], 64)
		if den > 0 {
			return num / den
		}
	}
	v, _ := strconv.ParseFloat(rate, 64)
	return v
}

// ExtractAudioWAV extracts 16kHz mono PCM audio for Faster-Whisper transcription.
func ExtractAudioWAV(ctx context.Context, ffmpegPath, videoPath, outWavPath string) error {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	cmd := exec.CommandContext(ctx, ffmpegPath,
		"-y",
		"-i", filepath.Clean(videoPath),
		"-vn",
		"-acodec", "pcm_s16le",
		"-ar", "16000",
		"-ac", "1",
		filepath.Clean(outWavPath),
	)
	return cmd.Run()
}

// SampleFramesBase64 extracts up to maxFrames representative JPEG frames for multimodal AI analysis.
func SampleFramesBase64(ctx context.Context, ffmpegPath, videoPath, tempDir string, durationSec float64, maxFrames int) ([]string, error) {
	if ffmpegPath == "" {
		ffmpegPath = "ffmpeg"
	}
	if maxFrames <= 0 {
		maxFrames = 3
	}
	if durationSec <= 0 {
		durationSec = 10
	}

	var encoded []string
	for i := 0; i < maxFrames; i++ {
		ts := (durationSec * float64(i+1)) / float64(maxFrames+1)
		framePath := filepath.Join(tempDir, fmt.Sprintf("frame_%d.jpg", i))
		cmd := exec.CommandContext(ctx, ffmpegPath,
			"-y",
			"-ss", fmt.Sprintf("%.2f", ts),
			"-i", filepath.Clean(videoPath),
			"-frames:v", "1",
			"-vf", "scale=512:-1",
			"-q:v", "5",
			framePath,
		)
		if err := cmd.Run(); err != nil {
			continue
		}
		raw, err := os.ReadFile(framePath)
		if err == nil {
			encoded = append(encoded, base64.StdEncoding.EncodeToString(raw))
		}
	}
	return encoded, nil
}
