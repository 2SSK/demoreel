package voice

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/execx"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

// kokoroVoices is the speaker table of Kokoro v1.0 as packaged by sherpa-onnx (speaker id = index). It matches
// the model's own `id2speaker` metadata.
var kokoroVoices = []string{"af_alloy", "af_aoede", "af_bella", "af_heart", "af_jessica", "af_kore", "af_nicole",
	"af_nova", "af_river", "af_sarah", "af_sky", "am_adam", "am_echo", "am_eric", "am_fenrir", "am_liam", "am_michael",
	"am_onyx", "am_puck", "am_santa", "bf_alice", "bf_emma", "bf_isabella", "bf_lily", "bm_daniel", "bm_fable",
	"bm_george", "bm_lewis", "ef_dora", "em_alex", "ff_siwis", "hf_alpha", "hf_beta", "hm_omega", "hm_psi", "if_sara",
	"im_nicola", "jf_alpha", "jf_gongitsune", "jf_nezumi", "jf_tebukuro", "jm_kumo", "pf_dora", "pm_alex", "pm_santa",
	"zf_xiaobei", "zf_xiaoni", "zf_xiaoxiao", "zf_xiaoyi", "zm_yunjian", "zm_yunxi", "zm_yunxia", "zm_yunyang",
	"em_santa"}

// Kokoro runs the Kokoro model through sherpa-onnx's `sherpa-onnx-offline-tts` CLI (keeps demoreel CGO-free).
type Kokoro struct {
	T *tools.Tools
}

// ID implements Provider.
func (k *Kokoro) ID() string { return "kokoro" }

// kokoroModel holds the files of one Kokoro model directory.
type kokoroModel struct {
	Dir, Model, Voices, Tokens string
}

// model finds the Kokoro model: v.Model (a directory or model file) or the newest kokoro-*multi-lang-v1_0 directory
// under the voice dir, preferring the full-precision model (faster than int8 on most laptop CPUs).
func (k *Kokoro) model(v spec.Voice) (kokoroModel, error) {
	var dirs []string
	if v.Model != "" {
		p := v.Model
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			p = filepath.Dir(p)
		}
		dirs = []string{p}
	} else {
		dirs = append(dirs, filepath.Join(k.T.VoiceDir, "kokoro-multi-lang-v1_0"),
			filepath.Join(k.T.VoiceDir, "kokoro-int8-multi-lang-v1_0"))
	}
	for _, d := range dirs {
		for _, name := range []string{"model.onnx", "model.int8.onnx"} {
			m := filepath.Join(d, name)
			if _, err := os.Stat(m); err == nil {
				return kokoroModel{Dir: d, Model: m, Voices: filepath.Join(d, "voices.bin"),
					Tokens: filepath.Join(d, "tokens.txt")}, nil
			}
		}
	}
	return kokoroModel{}, derr.New(derr.ToolMissing, "Kokoro model not found in %s", strings.Join(dirs, ", ")).
		WithHint("Run `demoreel doctor --install voice`, or use `voice: piper:en_US-lessac-medium`.")
}

// Check implements Provider.
func (k *Kokoro) Check(_ context.Context, v spec.Voice) error {
	if k.T.SherpaTTS == "" {
		return derr.New(derr.ToolMissing, "sherpa-onnx-offline-tts not found").
			WithHint("Run `demoreel doctor --install voice`, or set DEMOREEL_SHERPA_TTS.")
	}
	if _, err := k.model(v); err != nil {
		return err
	}
	_, _, err := kokoroSpeaker(v.Name)
	return err
}

// kokoroSpeaker returns the speaker id and lexicon file for a voice name.
func kokoroSpeaker(name string) (int, string, error) {
	for i, n := range kokoroVoices {
		if n != name {
			continue
		}
		switch name[0] {
		case 'a':
			return i, "lexicon-us-en.txt", nil
		case 'b':
			return i, "lexicon-gb-en.txt", nil
		default:
			return 0, "", derr.New(derr.VoiceUnknown, "Kokoro voice %q is not an English voice", name).
				WithHint("demoreel v1 supports English voices: af_*, am_* (US) and bf_*, bm_* (UK).")
		}
	}
	e := derr.New(derr.VoiceUnknown, "unknown Kokoro voice %q", name)
	var english []string
	for _, n := range kokoroVoices {
		if n[0] == 'a' || n[0] == 'b' {
			english = append(english, n)
		}
	}
	return 0, "", e.WithHint("English voices: %s. Try `demoreel voices`.", strings.Join(english, ", "))
}

// Fingerprint implements Provider.
func (k *Kokoro) Fingerprint(_ context.Context, v spec.Voice) (string, error) {
	m, err := k.model(v)
	if err != nil {
		return "", err
	}
	sum, err := FileSHA256(m.Model)
	if err != nil {
		return "", err
	}
	vs, err := FileSHA256(m.Voices)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("kokoro/%s/%s/%s/%s", filepath.Base(m.Model), sum[:16], vs[:16], v.Name), nil
}

// Synthesize implements Provider.
func (k *Kokoro) Synthesize(ctx context.Context, text string, v spec.Voice, outWAV string) error {
	m, err := k.model(v)
	if err != nil {
		return err
	}
	sid, lexicon, err := kokoroSpeaker(v.Name)
	if err != nil {
		return err
	}
	args := []string{
		"--kokoro-model=" + m.Model,
		"--kokoro-voices=" + m.Voices,
		"--kokoro-tokens=" + m.Tokens,
		"--kokoro-lexicon=" + filepath.Join(m.Dir, lexicon),
		"--kokoro-lang=en",
		"--kokoro-length-scale=" + strconv.FormatFloat(1/v.Speed, 'f', 3, 64),
		"--num-threads=" + strconv.Itoa(KokoroThreads()),
		"--sid=" + strconv.Itoa(sid),
		"--output-filename=" + outWAV,
		cleanForCLI(text),
	}
	if _, err := k.T.Runner.Run(ctx, execx.Cmd{Name: k.T.SherpaTTS, Args: args}); err != nil {
		return derr.New(derr.VoiceFailed, "Kokoro failed on %q", text).Wrap(err)
	}
	if st, err := os.Stat(outWAV); err != nil || st.Size() < 100 {
		return derr.New(derr.VoiceFailed, "Kokoro produced no audio for %q", text)
	}
	return nil
}

// KokoroThreads is the thread count per Kokoro process; several processes run in parallel.
func KokoroThreads() int { return 3 }

// KokoroParallel is how many Kokoro processes to run at once.
func KokoroParallel() int { return max(1, runtime.NumCPU()/KokoroThreads()) }

// cleanForCLI keeps text from being read as a flag by the CLI.
func cleanForCLI(s string) string {
	s = strings.TrimLeft(strings.TrimSpace(s), "-")
	return strings.TrimSpace(s)
}

// Voices implements Provider.
func (k *Kokoro) Voices(_ context.Context) ([]Info, error) {
	_, err := k.model(spec.Voice{})
	installed := err == nil && k.T.SherpaTTS != ""
	var out []Info
	for _, n := range kokoroVoices {
		lang := map[byte]string{'a': "en-US", 'b': "en-GB"}[n[0]]
		if lang == "" {
			continue
		}
		gender := map[byte]string{'f': "female", 'm': "male"}[n[1]]
		out = append(out, Info{Provider: "kokoro", Name: n, Language: lang, Gender: gender, Installed: installed})
	}
	return out, nil
}
