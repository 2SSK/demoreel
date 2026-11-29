// Package install downloads optional components on request: the sherpa-onnx TTS CLI and the Kokoro voice model.
// It is the only network use besides recording pages and the opt-in cloud voice, and it runs only when asked.
package install

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	sherpaVersion = "v2.0.3"
	releaseBase   = "https://github.com/k2-fsa/sherpa-onnx/releases/download/"
)

// sherpaAsset returns the static CLI archive for this OS/arch.
func sherpaAsset() (string, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		return "sherpa-onnx-" + sherpaVersion + "-linux-x64-static.tar.bz2", nil
	case "linux/arm64":
		return "sherpa-onnx-" + sherpaVersion + "-linux-aarch64-static.tar.bz2", nil
	case "darwin/arm64", "darwin/amd64":
		return "sherpa-onnx-" + sherpaVersion + "-osx-universal2-static.tar.bz2", nil
	}
	return "", fmt.Errorf("no prebuilt sherpa-onnx for %s/%s; build it from github.com/k2-fsa/sherpa-onnx and set DEMOREEL_SHERPA_TTS", runtime.GOOS, runtime.GOARCH)
}

// Voice installs the sherpa-onnx TTS binary and a Kokoro model into dir. full selects the fp32 model.
func Voice(ctx context.Context, dir string, full bool, log func(string)) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("voice dir: %w", err)
	}
	asset, err := sherpaAsset()
	if err != nil {
		return err
	}
	binDir := filepath.Join(dir, strings.TrimSuffix(asset, ".tar.bz2"), "bin")
	if _, err := os.Stat(filepath.Join(binDir, "sherpa-onnx-offline-tts")); err == nil {
		log("sherpa-onnx already installed")
	} else {
		log("downloading " + asset)
		keep := func(name string) bool { return path.Base(name) == "sherpa-onnx-offline-tts" }
		if err := fetchTarBz2(ctx, releaseBase+sherpaVersion+"/"+asset, dir, keep); err != nil {
			return err
		}
	}
	model := "kokoro-multi-lang-v1_0"
	if !full {
		model = "kokoro-int8-multi-lang-v1_0"
	}
	if _, err := os.Stat(filepath.Join(dir, model, "voices.bin")); err == nil {
		log(model + " already installed")
		return nil
	}
	log("downloading " + model + " (this is a few hundred MB)")
	keep := func(name string) bool {
		base := path.Base(name)
		return strings.HasSuffix(base, ".onnx") || base == "voices.bin" || base == "tokens.txt" ||
			strings.HasPrefix(base, "lexicon-") && strings.Contains(base, "en") || base == "LICENSE" || base == "README.md"
	}
	return fetchTarBz2(ctx, releaseBase+"tts-models/"+model+".tar.bz2", dir, keep)
}

// fetchTarBz2 streams a .tar.bz2 and extracts the entries keep accepts under dest, refusing paths that escape it.
func fetchTarBz2(ctx context.Context, url, dest string, keep func(string) bool) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", url, resp.StatusCode)
	}
	tr := tar.NewReader(bzip2.NewReader(resp.Body))
	root, _ := filepath.Abs(dest)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("extract: %w", err)
		}
		if h.Typeflag != tar.TypeReg || !keep(h.Name) {
			continue
		}
		target := filepath.Join(root, filepath.FromSlash(h.Name))
		if !strings.HasPrefix(target, root+string(os.PathSeparator)) {
			return fmt.Errorf("extract: unsafe path %q", h.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return fmt.Errorf("extract: %w", err)
		}
		mode := os.FileMode(0o640)
		if h.Mode&0o111 != 0 {
			mode = 0o750
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode) //nolint:gosec // checked above
		if err != nil {
			return fmt.Errorf("extract: %w", err)
		}
		if _, err := io.Copy(f, io.LimitReader(tr, 2<<30)); err != nil {
			_ = f.Close()
			return fmt.Errorf("extract %s: %w", h.Name, err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("extract: %w", err)
		}
	}
}
