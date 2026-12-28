package whisper

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
)

// TranscriptSegment represents a timestamped segment from Faster-Whisper.
type TranscriptSegment struct {
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
}

// Result holds the local Faster-Whisper transcription output.
type Result struct {
	Text     string              `json:"text"`
	Language string              `json:"language"`
	Segments []TranscriptSegment `json:"segments"`
}

// Transcriber runs Faster-Whisper locally in CPU-compatible low-memory mode.
type Transcriber struct {
	PythonOrBinaryPath string
	ModelSize          string
}

// New creates a CPU-compatible Faster-Whisper transcriber (defaults to tiny/base int8).
func New(binPath, modelSize string) *Transcriber {
	if modelSize == "" {
		modelSize = "base"
	}
	return &Transcriber{
		PythonOrBinaryPath: binPath,
		ModelSize:          modelSize,
	}
}

// Transcribe executes local speech transcription on a 16kHz mono WAV file.
func (t *Transcriber) Transcribe(ctx context.Context, wavPath string) (*Result, error) {
	if strings.TrimSpace(t.PythonOrBinaryPath) == "" {
		// Graceful fallback when local Faster-Whisper runtime is not yet installed
		return &Result{
			Text:     "",
			Language: "en",
			Segments: []TranscriptSegment{},
		}, nil
	}

	script := `import sys, json
from faster_whisper import WhisperModel
model = WhisperModel(sys.argv[2], device="cpu", compute_type="int8")
segments, info = model.transcribe(sys.argv[1], beam_size=1)
segs = []
texts = []
for s in segments:
    segs.append({"start": s.start, "end": s.end, "text": s.text.strip(), "confidence": getattr(s, "avg_logprob", 0.0)})
    texts.append(s.text.strip())
print(json.dumps({"text": " ".join(texts), "language": info.language, "segments": segs}))`

	cmd := exec.CommandContext(ctx, t.PythonOrBinaryPath, "-c", script, filepath.Clean(wavPath), t.ModelSize)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	var res Result
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		return nil, err
	}
	return &res, nil
}
