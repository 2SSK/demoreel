package serve

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRange(t *testing.T) {
	dir := t.TempDir()
	data := make([]byte, 1000)
	for i := range data {
		data[i] = byte(i % 251)
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "demo.mp4"), data, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>hi</h1>"), 0o600))
	srv := httptest.NewServer(Handler(dir))
	defer srv.Close()

	get := func(path, rng string) *http.Response {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		return resp
	}
	tests := []struct {
		rng    string
		status int
		want   []byte
	}{
		{"", 200, data},
		{"bytes=0-", 206, data},
		{"bytes=100-199", 206, data[100:200]},
		{"bytes=-500", 206, data[500:]},
		{"bytes=5000-6000", 416, nil},
	}
	for _, tc := range tests {
		resp := get("/demo.mp4", tc.rng)
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		assert.Equal(t, tc.status, resp.StatusCode, tc.rng)
		if tc.want != nil {
			assert.Equal(t, tc.want, body, tc.rng)
		}
		assert.Equal(t, "bytes", resp.Header.Get("Accept-Ranges"))
	}
	resp := get("/demo.mp4", "")
	assert.Equal(t, "video/mp4", resp.Header.Get("Content-Type"))
	_ = resp.Body.Close()

	resp = get("/", "")
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	assert.Equal(t, "<h1>hi</h1>", string(body))

	resp = get("/../../etc/passwd", "")
	_ = resp.Body.Close()
	assert.Equal(t, 404, resp.StatusCode)
}
