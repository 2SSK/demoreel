// Package derr defines demoreel's structured, user-facing errors and warnings.
//
// Every problem an author or agent can act on is a *Error with a stable Code, a one-sentence Message saying what
// is wrong and a Hint saying what to do. Errors carry the chapter and field path they belong to so an agent can
// fix the spec without a human.
package derr

import (
	"errors"
	"fmt"
	"strings"
)

// Code is a stable, machine-readable error code (see docs/BS.md §9).
type Code string

// Error codes.
const (
	SpecParse           Code = "SPEC_PARSE"
	SpecInvalidField    Code = "SPEC_INVALID_FIELD"
	SpecUnknownField    Code = "SPEC_UNKNOWN_FIELD"
	SpecChapterKind     Code = "SPEC_CHAPTER_KIND"
	SpecDuplicateID     Code = "SPEC_DUPLICATE_ID"
	SpecUnknownLayout   Code = "SPEC_UNKNOWN_LAYOUT"
	SpecFileMissing     Code = "SPEC_FILE_MISSING"
	SpecRawSelector     Code = "SPEC_RAW_SELECTOR"
	SpecLooksLikeSecret Code = "SPEC_LOOKS_LIKE_SECRET" //nolint:gosec // an error code, not a credential
	SpecBadPause        Code = "SPEC_BAD_PAUSE"
	SlideTextLong       Code = "SLIDE_TEXT_LONG"
	SlideOverflow       Code = "SLIDE_OVERFLOW"
	ThemeLowContrast    Code = "THEME_LOW_CONTRAST"
	ToolMissing         Code = "TOOL_MISSING"
	ToolVersion         Code = "TOOL_VERSION"
	VoiceFailed         Code = "VOICE_FAILED"
	VoiceUnknown        Code = "VOICE_UNKNOWN"
	VoiceAuth           Code = "VOICE_AUTH"
	VoiceQuota          Code = "VOICE_QUOTA"
	StepTimeout         Code = "STEP_TIMEOUT"
	StepNotFound        Code = "STEP_NOT_FOUND"
	StepNavigation      Code = "STEP_NAVIGATION"
	RecFramesDropped    Code = "REC_FRAMES_DROPPED"
	EditSpeedupCapped   Code = "EDIT_SPEEDUP_CAPPED"
	EditFrozenLong      Code = "EDIT_FROZEN_LONG"
	FFmpegFailed        Code = "FFMPEG_FAILED"
	Cancelled           Code = "CANCELLED"
	Internal            Code = "INTERNAL"
)

// Severity of a problem.
const (
	SevError   = "error"
	SevWarning = "warning"
)

// Error is a structured problem report. It implements error and wraps an optional cause.
type Error struct {
	Code         Code   `json:"code"`
	Severity     string `json:"severity"`
	Message      string `json:"message"`
	Hint         string `json:"hint,omitempty"`
	Chapter      string `json:"chapter,omitempty"`
	ChapterIndex *int   `json:"chapterIndex,omitempty"`
	Path         string `json:"path,omitempty"`
	Step         *int   `json:"step,omitempty"`
	Line         int    `json:"line,omitempty"`
	Column       int    `json:"column,omitempty"`
	File         string `json:"file,omitempty"`
	Err          error  `json:"-"`
}

// New returns an error-severity problem.
func New(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Severity: SevError, Message: fmt.Sprintf(format, args...)}
}

// Warn returns a warning-severity problem.
func Warn(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Severity: SevWarning, Message: fmt.Sprintf(format, args...)}
}

// WithHint sets the hint and returns e for chaining.
func (e *Error) WithHint(format string, args ...any) *Error {
	e.Hint = fmt.Sprintf(format, args...)
	return e
}

// WithPath sets the field path and returns e for chaining.
func (e *Error) WithPath(path string) *Error {
	e.Path = path
	return e
}

// WithChapter sets the chapter id and returns e for chaining.
func (e *Error) WithChapter(id string) *Error {
	e.Chapter = id
	return e
}

// WithStep sets the browser step index and returns e for chaining.
func (e *Error) WithStep(step int) *Error {
	e.Step = &step
	return e
}

// WithFile sets a related file (for example a screenshot) and returns e for chaining.
func (e *Error) WithFile(file string) *Error {
	e.File = file
	return e
}

// Wrap sets the underlying cause and returns e for chaining.
func (e *Error) Wrap(err error) *Error {
	e.Err = err
	return e
}

// IsWarning reports whether e is a warning.
func (e *Error) IsWarning() bool { return e.Severity == SevWarning }

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString(string(e.Code))
	if e.Chapter != "" {
		fmt.Fprintf(&b, " [%s]", e.Chapter)
	}
	if e.Path != "" {
		fmt.Fprintf(&b, " %s", e.Path)
	}
	b.WriteString(": ")
	b.WriteString(e.Message)
	if e.Err != nil {
		fmt.Fprintf(&b, ": %v", e.Err)
	}
	return b.String()
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// As returns the *Error inside err, or wraps err as INTERNAL.
func As(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return New(Internal, "%v", err).Wrap(err)
}

// List is a set of problems collected during validation or a build.
type List []*Error

// Errors returns only error-severity entries.
func (l List) Errors() List {
	var out List
	for _, e := range l {
		if !e.IsWarning() {
			out = append(out, e)
		}
	}
	return out
}

// Warnings returns only warning-severity entries.
func (l List) Warnings() List {
	var out List
	for _, e := range l {
		if e.IsWarning() {
			out = append(out, e)
		}
	}
	return out
}

// HasErrors reports whether any entry is an error.
func (l List) HasErrors() bool { return len(l.Errors()) > 0 }

// Err returns l as an error when it holds errors, else nil.
func (l List) Err() error {
	if !l.HasErrors() {
		return nil
	}
	return &ListError{List: l}
}

// ListError wraps several problems as one error.
type ListError struct{ List List }

func (le *ListError) Error() string {
	errs := le.List.Errors()
	if len(errs) == 1 {
		return errs[0].Error()
	}
	return fmt.Sprintf("%d problems, first: %s", len(errs), errs[0].Error())
}
