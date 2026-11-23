// Package tools locates the external programs demoreel uses and wraps the few ffprobe/ffmpeg queries shared by
// several stages.
package tools

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/execx"
)

// Tools holds resolved binary paths and the runner used to call them.
type Tools struct {
	FFmpeg    string
	FFprobe   string
	Chrome    string
	SherpaTTS string
	Piper     string
	VoiceDir  string
	Runner    execx.Runner
}

// Config are user overrides (demoreel.config.yaml or env).
type Config struct {
	FFmpeg    string `yaml:"ffmpeg"`
	FFprobe   string `yaml:"ffprobe"`
	Chrome    string `yaml:"chrome"`
	SherpaTTS string `yaml:"sherpaTts"`
	Piper     string `yaml:"piper"`
	VoiceDir  string `yaml:"voiceDir"`
}

// DefaultVoiceDir is where voice engines and models are installed: <user cache dir>/demoreel/voices.
func DefaultVoiceDir() string {
	if d := os.Getenv("DEMOREEL_VOICE_DIR"); d != "" {
		return d
	}
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "demoreel", "voices")
}

// Resolve finds every tool, using config, then env, then PATH and well-known locations. Missing tools are left
// empty; Doctor reports them.
func Resolve(c Config) *Tools {
	t := &Tools{Runner: execx.OS{}}
	t.VoiceDir = first(c.VoiceDir, DefaultVoiceDir())
	t.FFmpeg = find(first(c.FFmpeg, os.Getenv("DEMOREEL_FFMPEG")), "ffmpeg")
	t.FFprobe = find(first(c.FFprobe, os.Getenv("DEMOREEL_FFPROBE")), "ffprobe")
	t.Chrome = find(first(c.Chrome, os.Getenv("DEMOREEL_CHROME"), os.Getenv("CHROME_PATH")),
		"google-chrome-stable", "google-chrome", "chromium", "chromium-browser", "chrome",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium")
	t.Piper = find(first(c.Piper, os.Getenv("DEMOREEL_PIPER")), "piper")
	sherpa := first(c.SherpaTTS, os.Getenv("DEMOREEL_SHERPA_TTS"))
	if sherpa == "" {
		if m, _ := filepath.Glob(filepath.Join(t.VoiceDir, "sherpa-onnx-*", "bin", "sherpa-onnx-offline-tts")); len(m) > 0 {
			sherpa = m[len(m)-1]
		}
	}
	t.SherpaTTS = find(sherpa, "sherpa-onnx-offline-tts")
	return t
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// find returns the explicit path if it exists, else the first candidate found on PATH or as an absolute path.
func find(explicit string, candidates ...string) string {
	if explicit != "" {
		if p, err := exec.LookPath(explicit); err == nil {
			return p
		}
		return ""
	}
	for _, c := range candidates {
		if filepath.IsAbs(c) {
			if _, err := os.Stat(c); err == nil {
				return c
			}
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

// Duration returns a media file's duration in seconds.
func (t *Tools) Duration(ctx context.Context, path string) (float64, error) {
	out, err := t.Runner.Run(ctx, execx.Cmd{Name: t.FFprobe, Args: []string{"-v", "error", "-show_entries",
		"format=duration", "-of", "csv=p=0", path}})
	if err != nil {
		return 0, fmt.Errorf("probe %s: %w", path, err)
	}
	s := strings.TrimSpace(string(out))
	if s == "" || s == "N/A" {
		return 0, fmt.Errorf("probe %s: no duration", path)
	}
	d, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("probe %s: %w", path, err)
	}
	return d, nil
}

// FFmpegRun runs ffmpeg with -y -v error prepended.
func (t *Tools) FFmpegRun(ctx context.Context, args ...string) error {
	full := append([]string{"-hide_banner", "-v", "error", "-y"}, args...)
	if _, err := t.Runner.Run(ctx, execx.Cmd{Name: t.FFmpeg, Args: full}); err != nil {
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}

// Version returns the first line of `<bin> <flag>` output, trimmed.
func (t *Tools) Version(ctx context.Context, bin string, flag string) string {
	if bin == "" {
		return ""
	}
	out, err := t.Runner.Run(ctx, execx.Cmd{Name: bin, Args: []string{flag}})
	if err != nil && len(out) == 0 {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return line
}
