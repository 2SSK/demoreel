package browser

import (
	"context"
	"path/filepath"

	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/chrome"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

// Hook records a browser chapter during a build.
func Hook(ctx context.Context, b *build.Builder, ch *spec.Chapter, dir string) (any, error) {
	br, err := b.RecordBrowser(ctx)
	if err != nil {
		return nil, err
	}
	return Record(ctx, br, b.Spec, ch, dir, Options{ErrorDir: filepath.Join(b.OutDir(), "errors")})
}

// Preview runs a browser chapter up to its first screenshot step (or just after its first waitFor) and saves a PNG.
func Preview(ctx context.Context, s *spec.Spec, t *tools.Tools, idx int, out string) error {
	br, err := chrome.Launch(ctx, chrome.Options{Bin: t.Chrome, Headless: true, Width: s.Width(), Height: s.Height()})
	if err != nil {
		return err
	}
	defer br.Close()
	_, err = Record(ctx, br, s, &s.Chapters[idx], filepath.Dir(out), Options{Preview: out,
		ErrorDir: filepath.Join(s.Resolve(s.Output.Dir), "errors")})
	return err
}
