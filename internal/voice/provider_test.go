package voice

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/execx"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

// fakeRunner records commands and writes a fake WAV where the command asks for one.
type fakeRunner struct {
	cmds []execx.Cmd
}

func (f *fakeRunner) Run(_ context.Context, c execx.Cmd) ([]byte, error) {
	f.cmds = append(f.cmds, c)
	for i, a := range c.Args {
		switch {
		case strings.HasPrefix(a, "--output-filename="):
			_ = os.WriteFile(strings.TrimPrefix(a, "--output-filename="), make([]byte, 1000), 0o600)
		case a == "-f" && i+1 < len(c.Args):
			_ = os.WriteFile(c.Args[i+1], make([]byte, 1000), 0o600)
		}
	}
	return nil, nil
}

func kokoroDir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "kokoro-multi-lang-v1_0")
	require.NoError(t, os.MkdirAll(d, 0o750))
	for _, f := range []string{"model.onnx", "voices.bin", "tokens.txt", "lexicon-us-en.txt", "lexicon-gb-en.txt"} {
		require.NoError(t, os.WriteFile(filepath.Join(d, f), []byte(f), 0o600))
	}
	return filepath.Dir(d)
}

func TestKokoro(t *testing.T) {
	fr := &fakeRunner{}
	tl := &tools.Tools{SherpaTTS: "/bin/sherpa", VoiceDir: kokoroDir(t), Runner: fr}
	k := &Kokoro{T: tl}
	v := spec.Voice{Provider: "kokoro", Name: "bm_george", Speed: 1.25}
	require.NoError(t, k.Check(context.Background(), v))
	out := filepath.Join(t.TempDir(), "s.wav")
	require.NoError(t, k.Synthesize(context.Background(), "-- Hello there.", v, out))
	args := strings.Join(fr.cmds[0].Args, " ")
	assert.Contains(t, args, "--sid=26")
	assert.Contains(t, args, "lexicon-gb-en.txt")
	assert.Contains(t, args, "--kokoro-length-scale=0.800")
	assert.True(t, strings.HasSuffix(args, " Hello there."), "leading dashes are stripped so text is never a flag")

	fp1, err := k.Fingerprint(context.Background(), v)
	require.NoError(t, err)
	v2 := v
	v2.Name = "af_heart"
	fp2, _ := k.Fingerprint(context.Background(), v2)
	assert.NotEqual(t, fp1, fp2)

	err = k.Check(context.Background(), spec.Voice{Name: "af_nope"})
	assert.Equal(t, derr.VoiceUnknown, derr.As(err).Code)
	err = k.Check(context.Background(), spec.Voice{Name: "jf_alpha"})
	assert.Contains(t, derr.As(err).Hint, "English")

	voices, _ := k.Voices(context.Background())
	assert.Len(t, voices, 28)
	assert.True(t, voices[0].Installed)

	missing := &Kokoro{T: &tools.Tools{VoiceDir: t.TempDir(), Runner: fr}}
	assert.Equal(t, derr.ToolMissing, derr.As(missing.Check(context.Background(), v)).Code)
}

func TestPiper(t *testing.T) {
	fr := &fakeRunner{}
	dir := t.TempDir()
	model := filepath.Join(dir, "en_US-test-medium.onnx")
	require.NoError(t, os.WriteFile(model, []byte("m"), 0o600))
	p := &Piper{T: &tools.Tools{Piper: "/bin/piper", VoiceDir: dir, Runner: fr}}
	v := spec.Voice{Provider: "piper", Name: "x", Model: model, Speed: 1}
	require.NoError(t, p.Check(context.Background(), v))
	out := filepath.Join(dir, "o.wav")
	require.NoError(t, p.Synthesize(context.Background(), "Hi.", v, out))
	assert.Equal(t, "/bin/piper", fr.cmds[0].Name)
	assert.NotNil(t, fr.cmds[0].Stdin, "text goes on stdin")
	_, err := p.Fingerprint(context.Background(), v)
	require.NoError(t, err)
}

func TestElevenLabs(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("xi-api-key") != "k":
			w.WriteHeader(http.StatusUnauthorized)
		case strings.Contains(r.URL.Path, "quota"):
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_ = json.NewDecoder(r.Body).Decode(&got)
			_, _ = w.Write(make([]byte, 4800))
		}
	}))
	defer srv.Close()
	e := &ElevenLabs{BaseURL: srv.URL}
	v := spec.Voice{Provider: "elevenlabs", Name: "voice1", Speed: 1, Stability: 0.5}
	out := filepath.Join(t.TempDir(), "e.wav")

	t.Setenv("ELEVENLABS_API_KEY", "")
	assert.Equal(t, derr.VoiceAuth, derr.As(e.Synthesize(context.Background(), "Hi.", v, out)).Code)

	t.Setenv("ELEVENLABS_API_KEY", "k")
	require.NoError(t, e.Synthesize(context.Background(), "Hi there.", v, out))
	assert.Equal(t, "Hi there.", got["text"])
	b, _ := os.ReadFile(out)
	assert.Equal(t, "RIFF", string(b[:4]))
	assert.Len(t, b, 44+4800)

	t.Setenv("ELEVENLABS_API_KEY", "wrong")
	assert.Equal(t, derr.VoiceAuth, derr.As(e.Synthesize(context.Background(), "Hi.", v, out)).Code)
	t.Setenv("ELEVENLABS_API_KEY", "k")
	v.Name = "quota"
	assert.Equal(t, derr.VoiceQuota, derr.As(e.Synthesize(context.Background(), "Hi.", v, out)).Code)
}

func TestGet(t *testing.T) {
	_, err := Get(&tools.Tools{}, spec.Voice{Provider: "nope"})
	assert.Equal(t, derr.VoiceUnknown, derr.As(err).Code)
	p, err := Get(&tools.Tools{}, spec.Voice{Provider: "kokoro"})
	require.NoError(t, err)
	assert.Equal(t, "kokoro", p.ID())
}
