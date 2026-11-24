package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

// ElevenLabs is the opt-in cloud voice. The API key is read from ELEVENLABS_API_KEY only; only narration text is
// sent. Every sentence is cached, so it is paid for once.
type ElevenLabs struct {
	T       *tools.Tools
	BaseURL string       // default https://api.elevenlabs.io (tests point it at a fake)
	Client  *http.Client // default 60 s timeout
}

const (
	elevenModel      = "eleven_multilingual_v2"
	elevenSampleRate = 24000
	elevenKeyEnv     = "ELEVENLABS_API_KEY"
)

// ID implements Provider.
func (e *ElevenLabs) ID() string { return "elevenlabs" }

// Check implements Provider.
func (e *ElevenLabs) Check(_ context.Context, _ spec.Voice) error {
	if os.Getenv(elevenKeyEnv) == "" {
		return derr.New(derr.VoiceAuth, "%s is not set", elevenKeyEnv).
			WithHint("Export your ElevenLabs API key as %s, or switch to `voice: kokoro:af_heart`.", elevenKeyEnv)
	}
	return nil
}

// Fingerprint implements Provider.
func (e *ElevenLabs) Fingerprint(_ context.Context, v spec.Voice) (string, error) {
	return fmt.Sprintf("elevenlabs/%s/%s/s%.2f/st%.2f/sp%.2f", elevenModel, v.Name, v.Stability, v.Style, v.Speed), nil
}

// Synthesize implements Provider.
func (e *ElevenLabs) Synthesize(ctx context.Context, text string, v spec.Voice, outWAV string) error {
	if err := e.Check(ctx, v); err != nil {
		return err
	}
	base := e.BaseURL
	if base == "" {
		base = "https://api.elevenlabs.io"
	}
	client := e.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	body, _ := json.Marshal(map[string]any{
		"text":     text,
		"model_id": elevenModel,
		"voice_settings": map[string]any{
			"stability": v.Stability, "similarity_boost": 0.75, "style": v.Style, "speed": v.Speed,
		},
	})
	url := fmt.Sprintf("%s/v1/text-to-speech/%s?output_format=pcm_%d", base, v.Name, elevenSampleRate)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("elevenlabs request: %w", err)
	}
	req.Header.Set("xi-api-key", os.Getenv(elevenKeyEnv))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return derr.New(derr.VoiceFailed, "ElevenLabs request failed").Wrap(err)
	}
	defer func() { _ = resp.Body.Close() }()
	pcm, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return fmt.Errorf("elevenlabs read: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return derr.New(derr.VoiceAuth, "ElevenLabs rejected the API key").WithHint("Check %s.", elevenKeyEnv)
	case resp.StatusCode == http.StatusTooManyRequests || bytes.Contains(pcm, []byte("quota")):
		return derr.New(derr.VoiceQuota, "ElevenLabs quota or rate limit reached").
			WithHint("Wait, raise the quota, or switch to `voice: kokoro:af_heart`; finished sentences stay cached.")
	case resp.StatusCode != http.StatusOK:
		return derr.New(derr.VoiceFailed, "ElevenLabs returned %d: %s", resp.StatusCode, truncate(string(pcm), 300))
	}
	return writeWAV(outWAV, pcm, elevenSampleRate)
}

// Voices implements Provider. Listing account voices needs the API; demoreel lists a few well-known ones.
func (e *ElevenLabs) Voices(_ context.Context) ([]Info, error) {
	installed := os.Getenv(elevenKeyEnv) != ""
	return []Info{
		{Provider: "elevenlabs", Name: "21m00Tcm4TlvDq8ikWAM", Language: "en", Gender: "female (Rachel)", Installed: installed},
		{Provider: "elevenlabs", Name: "pNInz6obpgDQGcFmaJgB", Language: "en", Gender: "male (Adam)", Installed: installed},
	}, nil
}

// writeWAV wraps 16-bit mono PCM in a WAV header.
func writeWAV(path string, pcm []byte, rate int) error {
	var h bytes.Buffer
	w := func(v any) { _ = binary.Write(&h, binary.LittleEndian, v) }
	h.WriteString("RIFF")
	w(uint32(36 + len(pcm))) //nolint:gosec // capped at 64 MB by the reader
	h.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(1))        // PCM
	w(uint16(1))        // mono
	w(uint32(rate))     //nolint:gosec // constant sample rate
	w(uint32(rate * 2)) //nolint:gosec // constant sample rate
	w(uint16(2))
	w(uint16(16))
	h.WriteString("data")
	w(uint32(len(pcm))) //nolint:gosec // capped at 64 MB by the reader
	h.Write(pcm)
	if err := os.WriteFile(path, h.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write wav: %w", err)
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
