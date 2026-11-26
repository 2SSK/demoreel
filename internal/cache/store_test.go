package cache

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKey(t *testing.T) {
	a := Key(map[string]any{"b": 1, "a": []int{1, 2}})
	b := Key(map[string]any{"a": []int{1, 2}, "b": 1})
	assert.Equal(t, a, b, "map order does not matter")
	assert.NotEqual(t, a, Key(map[string]any{"a": []int{2, 1}, "b": 1}))
	assert.Len(t, a, 64)
}

func TestPutGet(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	key := Key("x")
	_, ok := s.Get("intro", "narrate", key)
	assert.False(t, ok)
	e, err := s.Put("intro", "narrate", key, map[string]string{"text": "hi"}, nil, func(dir string) (any, error) {
		return map[string]float64{"seconds": 1.5}, os.WriteFile(filepath.Join(dir, "a.wav"), []byte("data"), 0o600)
	})
	require.NoError(t, err)
	var data struct{ Seconds float64 }
	require.NoError(t, e.Decode(&data))
	assert.InDelta(t, 1.5, data.Seconds, 1e-9)

	got, ok := s.Get("intro", "narrate", key)
	require.True(t, ok)
	assert.Equal(t, e.Dir, got.Dir)
	b, err := os.ReadFile(got.Path("a.wav"))
	require.NoError(t, err)
	assert.Equal(t, "data", string(b))
}

func TestFailedPutLeavesNothing(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	key := Key("y")
	_, err := s.Put("c", "stage", key, nil, nil, func(dir string) (any, error) {
		_ = os.WriteFile(filepath.Join(dir, "partial"), []byte("x"), 0o600)
		return nil, errors.New("boom")
	})
	require.Error(t, err)
	_, ok := s.Get("c", "stage", key)
	assert.False(t, ok)
	entries, _ := os.ReadDir(filepath.Join(s.Root, "c"))
	assert.Empty(t, entries)
}

func TestDamagedEntryIsMiss(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	key := Key("z")
	e, err := s.Put("c", "stage", key, nil, nil, func(dir string) (any, error) {
		return nil, os.WriteFile(filepath.Join(dir, "f"), []byte("12345"), 0o600)
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(e.Path("f"), []byte("1"), 0o600))
	_, ok := s.Get("c", "stage", key)
	assert.False(t, ok)
}

func TestPrune(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	k1, k2 := Key(1), Key(2)
	for _, k := range []string{k1, k2} {
		_, err := s.Put("c", "st", k, nil, nil, func(string) (any, error) { return nil, nil })
		require.NoError(t, err)
	}
	n, err := s.Prune(map[string]bool{ID("c", "st", k1): true})
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	_, ok := s.Get("c", "st", k1)
	assert.True(t, ok)
	_, ok = s.Get("c", "st", k2)
	assert.False(t, ok)
}
