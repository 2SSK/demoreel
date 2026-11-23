package execx

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	out, err := OS{}.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "cat; echo $X"}, Stdin: strings.NewReader("hi "),
		Env: []string{"X=there"}})
	require.NoError(t, err)
	assert.Equal(t, "hi there\n", string(out))
}

func TestExitError(t *testing.T) {
	_, err := OS{}.Run(context.Background(), Cmd{Name: "sh", Args: []string{"-c", "echo bad >&2; exit 3"}})
	require.Error(t, err)
	assert.True(t, IsExit(err))
	var ee *ExitError
	require.True(t, errors.As(err, &ee))
	assert.Equal(t, "bad", ee.Stderr)
	assert.Contains(t, err.Error(), "sh -c")
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := OS{}.Run(ctx, Cmd{Name: "sleep", Args: []string{"5"}})
	require.Error(t, err)
	assert.False(t, IsExit(err), "cancellation is not reported as a tool failure")
	assert.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestTail(t *testing.T) {
	long := strings.Repeat("x", 3000)
	assert.Len(t, tail(long), stderrTail+len("…"))
}
