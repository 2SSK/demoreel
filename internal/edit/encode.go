package edit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/tools"
)

// ChapterInput describes one chapter's pieces.
type ChapterInput struct {
	Pictures    []string // card and/or picture MP4s in order, all encoded with tools.VideoArgs
	Seconds     float64  // total picture length
	Narration   string   // WAV
	NarrationAt float64  // seconds into the chapter where narration starts
	Out         string
}

// EncodeChapter joins the picture pieces (stream copy) and lays the narration at NarrationAt.
func EncodeChapter(ctx context.Context, t *tools.Tools, in ChapterInput) (float64, error) {
	list := in.Out + ".pictures.txt"
	if err := writeConcatList(list, in.Pictures); err != nil {
		return 0, err
	}
	defer func() { _ = os.Remove(list) }()
	af := fmt.Sprintf("[1:a]aresample=48000,adelay=%d:all=1,apad,atrim=duration=%s[a]",
		int(in.NarrationAt*1000+0.5), f3(in.Seconds))
	args := []string{"-f", "concat", "-safe", "0", "-i", list, "-i", in.Narration, "-filter_complex", af,
		"-map", "0:v", "-map", "[a]", "-c:v", "copy"}
	args = append(args, tools.AudioArgs()...)
	args = append(args, "-t", f3(in.Seconds), "-movflags", "+faststart", in.Out)
	if err := t.FFmpegRun(ctx, args...); err != nil {
		return 0, fmt.Errorf("encode chapter: %w", err)
	}
	return t.Duration(ctx, in.Out)
}

// Frame is one screencast frame on disk, shown from T until the next frame.
type Frame struct {
	T    float64 `json:"t"`
	Path string  `json:"path"`
}

// ClipList computes how long each frame is shown after retiming segments; frames outside every segment are dropped.
// It returns (path, duration) pairs in order.
func ClipList(frames []Frame, segs []Segment) ([]string, []float64) {
	if len(frames) == 0 || len(segs) == 0 {
		return nil, nil
	}
	end := segs[len(segs)-1].To
	var paths []string
	var durs []float64
	for i, f := range frames {
		a := f.T
		b := end
		if i+1 < len(frames) {
			b = frames[i+1].T
		}
		if i == 0 {
			a = min(a, segs[0].From) // the first frame also covers any blank lead before it
		}
		d := 0.0
		for _, s := range segs {
			lo, hi := max(a, s.From), min(b, s.To)
			if hi > lo {
				d += (hi - lo) / s.Speed
			}
		}
		if d > 1e-4 {
			paths = append(paths, f.Path)
			durs = append(durs, d)
		}
	}
	return paths, durs
}

// EncodeClip turns timestamped frames into a constant-frame-rate clip of exactly `length` seconds, retimed by
// segs and holding the last frame when the clip is shorter than length.
func EncodeClip(ctx context.Context, t *tools.Tools, frames []Frame, segs []Segment, length float64, w, h, fps int,
	out string) error {
	paths, durs := ClipList(frames, segs)
	if len(paths) == 0 {
		return fmt.Errorf("encode clip: no frames in the clip window")
	}
	var b strings.Builder
	b.WriteString("ffconcat version 1.0\n")
	for i, p := range paths {
		fmt.Fprintf(&b, "file '%s'\nduration %s\n", escapeConcat(p), strconv.FormatFloat(durs[i], 'f', 6, 64))
	}
	fmt.Fprintf(&b, "file '%s'\n", escapeConcat(paths[len(paths)-1])) // the concat demuxer needs the last file twice
	list := out + ".frames.txt"
	if err := os.WriteFile(list, []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("write frame list: %w", err)
	}
	defer func() { _ = os.Remove(list) }()
	vf := fmt.Sprintf("fps=%d,scale=%d:%d:flags=lanczos,setsar=1,tpad=stop_mode=clone:stop_duration=%s,trim=duration=%s,setpts=PTS-STARTPTS",
		fps, w, h, f3(length+1), f3(length))
	args := []string{"-f", "concat", "-safe", "0", "-i", list, "-vf", vf}
	args = append(args, tools.VideoArgs(fps)...)
	args = append(args, "-an", out)
	if err := t.FFmpegRun(ctx, args...); err != nil {
		return fmt.Errorf("encode clip: %w", err)
	}
	return nil
}

// JoinChapter is one finished chapter for the join.
type JoinChapter struct {
	Title   string
	Path    string
	Start   float64
	Seconds float64
}

// Join concatenates chapters (stream copy), adds chapter markers, a mov_text English subtitle track and
// faststart.
func Join(ctx context.Context, t *tools.Tools, title string, chapters []JoinChapter, cues []Cue, work, out string) error {
	paths := make([]string, len(chapters))
	for i, c := range chapters {
		paths[i] = c.Path
	}
	list := filepath.Join(work, "chapters.txt")
	if err := writeConcatList(list, paths); err != nil {
		return err
	}
	joined := filepath.Join(work, "joined.mp4")
	if err := t.FFmpegRun(ctx, "-f", "concat", "-safe", "0", "-i", list, "-c", "copy", joined); err != nil {
		return fmt.Errorf("join chapters: %w", err)
	}
	meta := filepath.Join(work, "metadata.txt")
	if err := os.WriteFile(meta, []byte(Metadata(title, chapters)), 0o600); err != nil {
		return fmt.Errorf("write metadata: %w", err)
	}
	srt := filepath.Join(work, "subtitles.srt")
	if err := os.WriteFile(srt, []byte(SRT(cues)), 0o600); err != nil {
		return fmt.Errorf("write subtitles: %w", err)
	}
	args := []string{"-i", joined, "-i", meta}
	maps := []string{"-map", "0:v", "-map", "0:a"}
	if len(cues) > 0 {
		args = append(args, "-i", srt)
		maps = append(maps, "-map", "2:s", "-c:s", "mov_text", "-metadata:s:s:0", "language=eng",
			"-metadata:s:s:0", "handler_name=English")
	}
	args = append(args, maps...)
	args = append(args, "-map_metadata", "1", "-map_chapters", "1", "-c:v", "copy", "-c:a", "copy",
		"-movflags", "+faststart", out)
	if err := t.FFmpegRun(ctx, args...); err != nil {
		return fmt.Errorf("final mux: %w", err)
	}
	return nil
}

// Metadata renders an FFMETADATA1 file with a title and one chapter marker per chapter.
func Metadata(title string, chapters []JoinChapter) string {
	var b strings.Builder
	fmt.Fprintf(&b, ";FFMETADATA1\ntitle=%s\nencoder=demoreel\n", metaEscape(title))
	for _, c := range chapters {
		fmt.Fprintf(&b, "[CHAPTER]\nTIMEBASE=1/1000\nSTART=%d\nEND=%d\ntitle=%s\n",
			int64(c.Start*1000+0.5), int64((c.Start+c.Seconds)*1000+0.5), metaEscape(c.Title))
	}
	return b.String()
}

func metaEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, "=", `\=`, ";", `\;`, "#", `\#`, "\n", `\`+"\n")
	return r.Replace(s)
}

func writeConcatList(path string, files []string) error {
	var b strings.Builder
	for _, f := range files {
		abs, err := filepath.Abs(f)
		if err != nil {
			return fmt.Errorf("concat list: %w", err)
		}
		fmt.Fprintf(&b, "file '%s'\n", escapeConcat(abs))
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("write concat list: %w", err)
	}
	return nil
}

func escapeConcat(p string) string { return strings.ReplaceAll(p, "'", `'\''`) }

func f3(f float64) string { return strconv.FormatFloat(f, 'f', 3, 64) }
