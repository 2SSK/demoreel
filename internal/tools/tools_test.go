package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "sherpa-onnx-v9-linux", "bin")
	require.NoError(t, os.MkdirAll(bin, 0o750))
	tts := filepath.Join(bin, "sherpa-onnx-offline-tts")
	require.NoError(t, os.WriteFile(tts, []byte("#!/bin/sh\necho sherpa 9\n"), 0o750)) //nolint:gosec // test executable
	tl := Resolve(Config{VoiceDir: dir, FFmpeg: "/definitely/not/here"})
	assert.Equal(t, tts, tl.SherpaTTS, "found inside the voice dir")
	assert.Empty(t, tl.FFmpeg, "an explicit path that doesn't exist is not silently replaced")
	assert.Equal(t, "sherpa 9", tl.Version(context.Background(), tts, "--version"))
	assert.Empty(t, tl.Version(context.Background(), "", "--version"))
}

func TestDefaultVoiceDir(t *testing.T) {
	t.Setenv("DEMOREEL_VOICE_DIR", "/x/voices")
	assert.Equal(t, "/x/voices", DefaultVoiceDir())
}

func TestArgs(t *testing.T) {
	assert.Contains(t, VideoArgs(30), "60")
	assert.Contains(t, AudioArgs(), "aac")
}
