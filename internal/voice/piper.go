package voice

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/execx"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

// Piper runs the piper CLI. It is small and very fast: good for CI and draft builds.
type Piper struct {
	T *tools.Tools
}

// ID implements Provider.
func (p *Piper) ID() string { return "piper" }

func (p *Piper) dirs() []string {
	home, _ := os.UserHomeDir()
	return []string{filepath.Join(p.T.VoiceDir, "piper"), filepath.Join(home, ".local", "share", "piper-voices")}
}

func (p *Piper) model(v spec.Voice) (string, error) {
	if v.Model != "" {
		if _, err := os.Stat(v.Model); err == nil {
			return v.Model, nil
		}
	}
	for _, d := range p.dirs() {
		m := filepath.Join(d, v.Name+".onnx")
		if _, err := os.Stat(m); err == nil {
			return m, nil
		}
	}
	return "", derr.New(derr.ToolMissing, "piper voice %q not found in %s", v.Name, strings.Join(p.dirs(), ", ")).
		WithHint("Download %s.onnx and .onnx.json from huggingface.co/rhasspy/piper-voices into one of those folders.", v.Name)
}

// Check implements Provider.
func (p *Piper) Check(_ context.Context, v spec.Voice) error {
	if p.T.Piper == "" {
		return derr.New(derr.ToolMissing, "piper not found").WithHint("Install piper (`pip install piper-tts`) or set DEMOREEL_PIPER.")
	}
	_, err := p.model(v)
	return err
}

// Fingerprint implements Provider.
func (p *Piper) Fingerprint(_ context.Context, v spec.Voice) (string, error) {
	m, err := p.model(v)
	if err != nil {
		return "", err
	}
	sum, err := FileSHA256(m)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("piper/%s/%s", v.Name, sum[:16]), nil
}

// Synthesize implements Provider.
func (p *Piper) Synthesize(ctx context.Context, text string, v spec.Voice, outWAV string) error {
	m, err := p.model(v)
	if err != nil {
		return err
	}
	args := []string{"-m", m, "-f", outWAV, "--length-scale", strconv.FormatFloat(1/v.Speed, 'f', 3, 64),
		"--sentence-silence", "0"}
	if _, err := p.T.Runner.Run(ctx, execx.Cmd{Name: p.T.Piper, Args: args, Stdin: strings.NewReader(text)}); err != nil {
		return derr.New(derr.VoiceFailed, "piper failed on %q", text).Wrap(err)
	}
	return nil
}

// Voices implements Provider.
func (p *Piper) Voices(_ context.Context) ([]Info, error) {
	var out []Info
	for _, d := range p.dirs() {
		files, _ := filepath.Glob(filepath.Join(d, "*.onnx"))
		for _, f := range files {
			name := strings.TrimSuffix(filepath.Base(f), ".onnx")
			lang, _, _ := strings.Cut(name, "-")
			out = append(out, Info{Provider: "piper", Name: name, Language: strings.ReplaceAll(lang, "_", "-"), Installed: true})
		}
	}
	return out, nil
}
