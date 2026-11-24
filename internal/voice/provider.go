package voice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

// Provider synthesises speech.
type Provider interface {
	ID() string
	// Fingerprint identifies the exact engine, model and voice; it goes into cache keys.
	Fingerprint(ctx context.Context, v spec.Voice) (string, error)
	// Synthesize writes one sentence to outWAV.
	Synthesize(ctx context.Context, text string, v spec.Voice, outWAV string) error
	// Voices lists the voices this provider can use.
	Voices(ctx context.Context) ([]Info, error)
	// Check reports whether the provider is usable (engine and model present, key set).
	Check(ctx context.Context, v spec.Voice) error
}

// Info describes one voice.
type Info struct {
	Provider  string `json:"provider"`
	Name      string `json:"name"`
	Language  string `json:"language"`
	Gender    string `json:"gender"`
	Installed bool   `json:"installed"`
}

// Providers builds the provider set for the given tools.
func Providers(t *tools.Tools) map[string]Provider {
	return map[string]Provider{
		"kokoro":     &Kokoro{T: t},
		"piper":      &Piper{T: t},
		"elevenlabs": &ElevenLabs{T: t},
	}
}

// Get returns the provider for v.
func Get(t *tools.Tools, v spec.Voice) (Provider, error) {
	p, ok := Providers(t)[v.Provider]
	if !ok {
		return nil, derr.New(derr.VoiceUnknown, "unknown voice provider %q", v.Provider).WithHint("Use kokoro, piper or elevenlabs.")
	}
	return p, nil
}

// fileHashes memoises sha256 of large model files per path+size+mtime for the life of the process.
var fileHashes sync.Map

// FileSHA256 returns the hex sha256 of a file, memoised.
func FileSHA256(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", path, err)
	}
	key := fmt.Sprintf("%s|%d|%d", path, st.Size(), st.ModTime().UnixNano())
	if v, ok := fileHashes.Load(key); ok {
		return v.(string), nil
	}
	f, err := os.Open(path) //nolint:gosec // model path from config
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	fileHashes.Store(key, sum)
	return sum, nil
}
