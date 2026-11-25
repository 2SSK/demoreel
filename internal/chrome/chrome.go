// Package chrome launches and talks to headless Chrome over CDP (via rod). It is shared by slide capture and
// browser recording.
package chrome

import (
	"context"
	"fmt"
	"strconv"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/2SSK/demoreel/internal/derr"
)

// Browser is a running Chrome.
type Browser struct {
	*rod.Browser
	l *launcher.Launcher
}

// Options configure a launch.
type Options struct {
	Bin      string
	Headless bool
	Width    int
	Height   int
}

// Launch starts Chrome. The returned Browser must be closed.
func Launch(ctx context.Context, o Options) (*Browser, error) {
	if o.Bin == "" {
		return nil, derr.New(derr.ToolMissing, "Chrome or Chromium not found").
			WithHint("Install Google Chrome or Chromium, or set DEMOREEL_CHROME to its path.")
	}
	l := launcher.New().Context(ctx).Bin(o.Bin).Leakless(false).Headless(o.Headless).
		Set("hide-scrollbars").
		Set("force-device-scale-factor", "1").
		Set("font-render-hinting", "none").
		Set("disable-features", "Translate,MediaRouter,OptimizationHints").
		Set("autoplay-policy", "no-user-gesture-required").
		Set("mute-audio")
	if o.Width > 0 {
		l = l.Set("window-size", strconv.Itoa(o.Width)+","+strconv.Itoa(o.Height))
	}
	u, err := l.Launch()
	if err != nil {
		return nil, derr.New(derr.ToolMissing, "can't start Chrome (%s)", o.Bin).Wrap(err).
			WithHint("Check that the browser runs: %s --version", o.Bin)
	}
	b := rod.New().ControlURL(u).Context(ctx)
	if err := b.Connect(); err != nil {
		l.Kill()
		return nil, fmt.Errorf("connect to chrome: %w", err)
	}
	return &Browser{Browser: b, l: l}, nil
}

// Close shuts Chrome down.
func (b *Browser) Close() {
	if b == nil {
		return
	}
	_ = b.Browser.Close()
	b.l.Kill()
	b.l.Cleanup()
}

// Page opens a blank page with a fixed CSS-pixel viewport at device scale 1.
func (b *Browser) Page(w, h int) (*rod.Page, error) {
	p, err := b.Browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		return nil, fmt.Errorf("open page: %w", err)
	}
	if err := p.SetViewport(&proto.EmulationSetDeviceMetricsOverride{Width: w, Height: h, DeviceScaleFactor: 1}); err != nil {
		_ = p.Close()
		return nil, fmt.Errorf("set viewport: %w", err)
	}
	return p, nil
}

// IncognitoPage opens a page in a fresh browser context (separate cookies and storage).
func (b *Browser) IncognitoPage(w, h int) (*rod.Page, *rod.Browser, error) {
	inc, err := b.Incognito()
	if err != nil {
		return nil, nil, fmt.Errorf("incognito context: %w", err)
	}
	p, err := inc.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		return nil, nil, fmt.Errorf("open page: %w", err)
	}
	if err := p.SetViewport(&proto.EmulationSetDeviceMetricsOverride{Width: w, Height: h, DeviceScaleFactor: 1}); err != nil {
		_ = p.Close()
		return nil, nil, fmt.Errorf("set viewport: %w", err)
	}
	return p, inc, nil
}

// Version returns the browser product string, e.g. "Chrome/158.0.8127.88".
func (b *Browser) Version() string {
	v, err := proto.BrowserGetVersion{}.Call(b)
	if err != nil {
		return ""
	}
	return v.Product
}

// JPEG captures the viewport as JPEG.
func JPEG(p *rod.Page, quality int) ([]byte, error) {
	res, err := proto.PageCaptureScreenshot{Format: proto.PageCaptureScreenshotFormatJpeg, Quality: &quality,
		OptimizeForSpeed: true}.Call(p)
	if err != nil {
		return nil, fmt.Errorf("screenshot: %w", err)
	}
	return res.Data, nil
}

// PNG captures the viewport as PNG.
func PNG(p *rod.Page) ([]byte, error) {
	res, err := proto.PageCaptureScreenshot{Format: proto.PageCaptureScreenshotFormatPng}.Call(p)
	if err != nil {
		return nil, fmt.Errorf("screenshot: %w", err)
	}
	return res.Data, nil
}
