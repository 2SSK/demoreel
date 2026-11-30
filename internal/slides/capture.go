package slides

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/go-rod/rod"

	"github.com/2SSK/demoreel/internal/chrome"
	"github.com/2SSK/demoreel/internal/execx"
	"github.com/2SSK/demoreel/internal/tools"
)

// CaptureResult reports a frame-stepped capture.
type CaptureResult struct {
	Frames       int      `json:"frames"`
	UniqueFrames int      `json:"uniqueFrames"`
	Seconds      float64  `json:"seconds"`
	Overflow     []string `json:"overflow,omitempty"`
}

// Capture renders the page at htmlPath frame by frame for `length` seconds and encodes it to out (H.264).
//
// Slides are not recorded in real time: every animation is paused and seeked to i/fps before each screenshot, so
// the output is deterministic and exactly length·fps frames long. When nothing on the page changed since the
// last frame, the previous image is reused without a screenshot, which makes static stretches nearly free.
func Capture(ctx context.Context, br *chrome.Browser, t *tools.Tools, htmlPath string, w, h, fps int,
	length float64, out string) (CaptureResult, error) {
	var res CaptureResult
	page, err := open(br, htmlPath, w, h)
	if err != nil {
		return res, err
	}
	defer func() { _ = page.Close() }()

	n := int(math.Ceil(length*float64(fps) - 1e-9))
	pr, pw := io.Pipe()
	args := append([]string{"-hide_banner", "-v", "error", "-y", "-f", "image2pipe", "-framerate", strconv.Itoa(fps),
		"-c:v", "mjpeg", "-i", "-", "-vf", fmt.Sprintf("scale=%d:%d:flags=lanczos,setsar=1", w, h), "-frames:v",
		strconv.Itoa(n)}, tools.VideoArgs(fps)...)
	args = append(args, "-an", out)
	done := make(chan error, 1)
	go func() {
		_, err := t.Runner.Run(ctx, execx.Cmd{Name: t.FFmpeg, Args: args, Stdin: pr})
		_ = pr.CloseWithError(err)
		done <- err
	}()

	var last []byte
	prevSig := ""
	for i := range n {
		if ctx.Err() != nil {
			_ = pw.CloseWithError(ctx.Err())
			_ = wait(done) // the capture error is already being returned
			return res, fmt.Errorf("capture: %w", ctx.Err())
		}
		sig, err := seek(page, float64(i)/float64(fps))
		if err != nil {
			_ = pw.CloseWithError(err)
			_ = wait(done) // the capture error is already being returned
			return res, err
		}
		if last == nil || sig != prevSig {
			last, err = chrome.JPEG(page, 95)
			if err != nil {
				_ = pw.CloseWithError(err)
				_ = wait(done) // the capture error is already being returned
				return res, err
			}
			res.UniqueFrames++
		}
		prevSig = sig
		if _, err := pw.Write(last); err != nil {
			_ = wait(done) // the capture error is already being returned
			return res, fmt.Errorf("feed ffmpeg: %w", err)
		}
	}
	_ = pw.Close()
	if err := <-done; err != nil {
		return res, fmt.Errorf("encode slide: %w", err)
	}
	res.Frames = n
	res.Seconds = float64(n) / float64(fps)
	return res, nil
}

// Layout is the geometry of a slide's final state (see assets/extract.js), used to build native deck shapes.
type Layout struct {
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Background *Color  `json:"background"`
	Shapes     []Shape `json:"shapes"`
}

// Color is a hex colour with alpha.
type Color struct {
	Hex   string  `json:"hex"`
	Alpha float64 `json:"alpha"`
}

// Shape is one extracted element.
type Shape struct {
	Kind       string  `json:"kind"` // box | text | image | line
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	W          float64 `json:"w"`
	H          float64 `json:"h"`
	Fill       *Color  `json:"fill,omitempty"`
	Line       *Color  `json:"line,omitempty"`
	LineWidth  float64 `json:"lineWidth,omitempty"`
	Radius     float64 `json:"radius,omitempty"`
	Ellipse    bool    `json:"ellipse,omitempty"`
	Text       string  `json:"text,omitempty"`
	Size       float64 `json:"size,omitempty"`
	Weight     int     `json:"weight,omitempty"`
	Color      *Color  `json:"color,omitempty"`
	Align      string  `json:"align,omitempty"`
	VAlign     string  `json:"valign,omitempty"`
	Spacing    float64 `json:"spacing,omitempty"`
	Mono       bool    `json:"mono,omitempty"`
	LineHeight float64 `json:"lineHeight,omitempty"`
	Src        string  `json:"src,omitempty"`
	Fit        string  `json:"fit,omitempty"`
	NW         int     `json:"nw,omitempty"`
	NH         int     `json:"nh,omitempty"`
	X1         float64 `json:"x1,omitempty"`
	Y1         float64 `json:"y1,omitempty"`
	X2         float64 `json:"x2,omitempty"`
	Y2         float64 `json:"y2,omitempty"`
	Width      float64 `json:"width,omitempty"`
	Dash       bool    `json:"dash,omitempty"`
	Arrow      bool    `json:"arrow,omitempty"`
}

// Still writes a PNG of the page's final state (every item shown) and returns any overflowing items and the
// extracted layout.
func Still(br *chrome.Browser, htmlPath string, w, h int, out string) ([]string, *Layout, error) {
	page, err := open(br, htmlPath, w, h)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = page.Close() }()
	if _, err := page.Eval(`() => window.__demoreel.final()`); err != nil {
		return nil, nil, fmt.Errorf("final state: %w", err)
	}
	png, err := chrome.PNG(page)
	if err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(out, png, 0o600); err != nil {
		return nil, nil, fmt.Errorf("write still: %w", err)
	}
	var layout Layout
	if r, err := page.Eval(`() => window.__demoreelExtract ? window.__demoreelExtract() : null`); err != nil {
		return nil, nil, fmt.Errorf("extract layout: %w", err)
	} else if !r.Value.Nil() {
		if err := json.Unmarshal([]byte(r.Value.JSON("", "")), &layout); err != nil {
			return nil, nil, fmt.Errorf("decode layout: %w", err)
		}
	}
	return overflow(page), &layout, nil
}

func open(br *chrome.Browser, htmlPath string, w, h int) (*rod.Page, error) {
	page, err := br.Page(w, h)
	if err != nil {
		return nil, err
	}
	page = page.Timeout(60 * time.Second)
	if err := page.Navigate(fileURL(htmlPath)); err != nil {
		_ = page.Close()
		return nil, fmt.Errorf("load slide: %w", err)
	}
	if err := page.WaitLoad(); err != nil {
		_ = page.Close()
		return nil, fmt.Errorf("load slide: %w", err)
	}
	if _, err := page.Eval(`async () => { await document.fonts.ready;
		await Promise.all([...document.images].map(i => i.complete ? 0 : new Promise(r => { i.onload = i.onerror = r; })));
		return !!(window.__demoreel && window.__demoreel.ready); }`); err != nil {
		_ = page.Close()
		return nil, fmt.Errorf("wait for slide assets: %w", err)
	}
	return page.CancelTimeout(), nil
}

func seek(page *rod.Page, t float64) (string, error) {
	r, err := page.Eval(`(t) => window.__demoreel.seek(t)`, t)
	if err != nil {
		return "", fmt.Errorf("seek %.3f: %w", t, err)
	}
	return r.Value.Str(), nil
}

func overflow(page *rod.Page) []string {
	r, err := page.Eval(`() => window.__demoreel.overflow()`)
	if err != nil {
		return nil
	}
	var out []string
	for _, v := range r.Value.Arr() {
		out = append(out, v.Str())
	}
	return out
}

// SaveFrame writes a JPEG of time t (for previews of a moment).
func SaveFrame(br *chrome.Browser, htmlPath string, w, h int, t float64, out string) error {
	page, err := open(br, htmlPath, w, h)
	if err != nil {
		return err
	}
	defer func() { _ = page.Close() }()
	if _, err := seek(page, t); err != nil {
		return err
	}
	png, err := chrome.PNG(page)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, png, 0o600); err != nil {
		return fmt.Errorf("write frame: %w", err)
	}
	return nil
}

// wait returns ffmpeg's result once it has exited.
func wait(done <-chan error) error { return <-done }
