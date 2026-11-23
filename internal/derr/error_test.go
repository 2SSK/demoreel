package derr

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestError(t *testing.T) {
	cause := errors.New("boom")
	e := New(StepTimeout, "no %s", "button").WithHint("Check %d", 1).WithPath("chapters[0].x").WithChapter("a").
		WithStep(3).WithFile("f.png").Wrap(cause)
	assert.Equal(t, "STEP_TIMEOUT [a] chapters[0].x: no button: boom", e.Error())
	assert.Equal(t, "Check 1", e.Hint)
	assert.Equal(t, 3, *e.Step)
	assert.ErrorIs(t, e, cause)
	assert.False(t, e.IsWarning())
	assert.True(t, Warn(SlideOverflow, "x").IsWarning())

	wrapped := fmt.Errorf("outer: %w", e)
	assert.Same(t, e, As(wrapped))
	assert.Equal(t, Internal, As(errors.New("plain")).Code)
	assert.Nil(t, As(nil))
}

func TestList(t *testing.T) {
	l := List{New(SpecParse, "a"), Warn(SpecRawSelector, "b"), New(SpecInvalidField, "c")}
	assert.Len(t, l.Errors(), 2)
	assert.Len(t, l.Warnings(), 1)
	assert.True(t, l.HasErrors())
	assert.Contains(t, l.Err().Error(), "2 problems")
	assert.NoError(t, List{Warn(SpecRawSelector, "b")}.Err())
	assert.Equal(t, "SPEC_PARSE: a", List{New(SpecParse, "a")}.Err().Error())
}
