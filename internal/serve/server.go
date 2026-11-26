// Package serve is a small static file server with HTTP Range support, so the player can seek the video.
package serve

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	for ext, typ := range map[string]string{".mp4": "video/mp4", ".vtt": "text/vtt; charset=utf-8",
		".json": "application/json", ".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		".webm": "video/webm", ".wav": "audio/wav"} {
		_ = mime.AddExtensionType(ext, typ)
	}
}

// Handler serves files under root. http.ServeContent handles Range, If-Range and 206/416 responses; requests are
// confined to root by os.DirFS-style path cleaning.
func Handler(root string) http.Handler {
	abs, _ := filepath.Abs(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := path.Clean("/" + r.URL.Path)
		if strings.HasSuffix(p, "/") || p == "/" {
			p = path.Join(p, "index.html")
		}
		full := filepath.Join(abs, filepath.FromSlash(p))
		if full != abs && !strings.HasPrefix(full, abs+string(os.PathSeparator)) {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(full) //nolint:gosec // confined to root above
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = f.Close() }()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	})
}

// Serve listens on addr and serves root until ctx ends. ready receives the URL once listening.
func Serve(ctx context.Context, root, addr string, ready func(url string)) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	srv := &http.Server{Handler: Handler(root), ReadHeaderTimeout: 10 * time.Second}
	go func() { //nolint:gosec // shutdown must outlive the cancelled ctx
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second) //nolint:contextcheck // ctx is already done
		defer cancel()
		_ = srv.Shutdown(sctx) //nolint:contextcheck // ctx is already done
	}()
	if ready != nil {
		ready("http://" + ln.Addr().String() + "/")
	}
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
