package voice

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/tools"
)

// SampleRate of assembled narration.
const SampleRate = 48000

// Span is where a sentence sits in the assembled narration.
type Span struct {
	Index   int     `json:"index"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Spoken  string  `json:"spoken"`
	Written string  `json:"written"`
}

// Part is one trimmed sentence ready for assembly.
type Part struct {
	Path     string
	Seconds  float64
	GapAfter float64
	Sentence Sentence
}

// trimFilter removes leading/trailing silence and adds short fades so joins never click.
const trimFilter = "aresample=48000,aformat=sample_fmts=s16:channel_layouts=mono," +
	"silenceremove=start_periods=1:start_threshold=-50dB:start_silence=0.02," +
	"areverse,silenceremove=start_periods=1:start_threshold=-50dB:start_silence=0.05," +
	"afade=t=in:d=0.015,areverse,afade=t=in:d=0.01"

// Trim normalises a raw sentence to 48 kHz mono, trims silence and returns its length.
func Trim(ctx context.Context, t *tools.Tools, in, out string) (float64, error) {
	if err := t.FFmpegRun(ctx, "-i", in, "-af", trimFilter, "-c:a", "pcm_s16le", out); err != nil {
		return 0, fmt.Errorf("trim sentence: %w", err)
	}
	d, err := t.Duration(ctx, out)
	if err != nil {
		return 0, err
	}
	if d < 0.05 {
		return 0, fmt.Errorf("sentence audio is silent after trimming (%s)", in)
	}
	return d, nil
}

// Assemble joins parts with their gaps after `lead` seconds of silence, normalises loudness to `lufs` and writes a
// 48 kHz mono WAV. It returns each sentence's span and the total length.
func Assemble(ctx context.Context, t *tools.Tools, parts []Part, lead, lufs float64, out string) ([]Span, float64, error) {
	if len(parts) == 0 {
		return nil, 0, fmt.Errorf("assemble: no sentences")
	}
	var args []string
	var graph strings.Builder
	var labels []string
	silence := func(d float64) {
		label := fmt.Sprintf("[g%d]", len(labels))
		fmt.Fprintf(&graph, "aevalsrc=0:s=%d:c=mono:d=%s%s;", SampleRate, ff(d), label)
		labels = append(labels, label)
	}
	spans := make([]Span, 0, len(parts))
	clock := 0.0
	if lead > 0 {
		silence(lead)
		clock += lead
	}
	for i, p := range parts {
		args = append(args, "-i", p.Path)
		labels = append(labels, fmt.Sprintf("[%d:a]", i))
		spans = append(spans, Span{Index: p.Sentence.Index, Start: clock, End: clock + p.Seconds,
			Spoken: p.Sentence.Spoken, Written: p.Sentence.Written})
		clock += p.Seconds
		if i < len(parts)-1 && p.GapAfter > 0 {
			silence(p.GapAfter)
			clock += p.GapAfter
		}
	}
	fmt.Fprintf(&graph, "%sconcat=n=%d:v=0:a=1[c];[c]loudnorm=I=%s:TP=-1.5:LRA=11,aresample=%d,"+
		"aformat=sample_fmts=s16:channel_layouts=mono,atrim=duration=%s[o]",
		strings.Join(labels, ""), len(labels), ff(lufs), SampleRate, ff(clock))
	args = append(args, "-filter_complex", graph.String(), "-map", "[o]", "-c:a", "pcm_s16le", out)
	if err := t.FFmpegRun(ctx, args...); err != nil {
		return nil, 0, fmt.Errorf("assemble narration: %w", err)
	}
	return spans, clock, nil
}

// Silence writes `seconds` of silence (for chapters without narration).
func Silence(ctx context.Context, t *tools.Tools, seconds float64, out string) error {
	if err := t.FFmpegRun(ctx, "-f", "lavfi", "-i", fmt.Sprintf("anullsrc=r=%d:cl=mono", SampleRate),
		"-t", ff(seconds), "-c:a", "pcm_s16le", out); err != nil {
		return fmt.Errorf("silence: %w", err)
	}
	return nil
}

func ff(f float64) string { return strconv.FormatFloat(f, 'f', 3, 64) }
