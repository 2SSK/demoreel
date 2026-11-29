package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/2SSK/demoreel/internal/derr"
)

// Exit codes (docs/TRD.md §11).
const (
	ExitOK          = 0
	ExitFailed      = 1
	ExitSpecInvalid = 2
	ExitToolMissing = 3
	ExitCancelled   = 130
)

// ExitError carries an exit code out of a command.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit %d", e.Code)
	}
	return e.Err.Error()
}

func (e *ExitError) Unwrap() error { return e.Err }

// out writes human or JSON output.
type out struct {
	w     io.Writer
	json  bool
	color bool
}

func newOut(w io.Writer, jsonMode bool) *out {
	color := false
	if f, ok := w.(*os.File); ok && !jsonMode && os.Getenv("NO_COLOR") == "" {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			color = true
		}
	}
	return &out{w: w, json: jsonMode, color: color}
}

func (o *out) paint(code, s string) string {
	if !o.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (o *out) ok(s string) string   { return o.paint("32", "✓") + " " + s }
func (o *out) bad(s string) string  { return o.paint("31", "✗") + " " + s }
func (o *out) warn(s string) string { return o.paint("33", "⚠") + " " + s }
func (o *out) dim(s string) string  { return o.paint("2", s) }

func (o *out) printf(format string, args ...any) { _, _ = fmt.Fprintf(o.w, format, args...) }

func (o *out) jsonLine(v any) {
	b, _ := json.Marshal(v)
	_, _ = o.w.Write(append(b, '\n'))
}

// problem prints one error or warning in the house style:
//
//	✗ chapters[2] (id: ask) › browser[3].click
//	  Unknown step "clik".
//	  Did you mean "click"?
func (o *out) problem(e *derr.Error) {
	where := e.Path
	if e.Chapter != "" && e.ChapterIndex != nil {
		rest := strings.TrimPrefix(e.Path, fmt.Sprintf("chapters[%d]", *e.ChapterIndex))
		rest = strings.TrimPrefix(rest, ".")
		where = fmt.Sprintf("chapters[%d] (id: %s)", *e.ChapterIndex, e.Chapter)
		if rest != "" {
			where += " › " + rest
		}
	} else if e.Chapter != "" {
		where = "chapter " + e.Chapter + " " + where
	}
	if where == "" {
		where = string(e.Code)
	}
	if e.Line > 0 {
		where += o.dim(fmt.Sprintf("  (line %d)", e.Line))
	}
	if e.IsWarning() {
		o.printf("%s\n", o.warn(where))
	} else {
		o.printf("%s\n", o.bad(where))
	}
	msg := e.Message
	if e.Err != nil && e.Code != derr.SpecParse {
		msg += ": " + firstLine(e.Err.Error())
	}
	o.printf("  %s\n", capitalise(msg))
	if e.Hint != "" {
		o.printf("  %s\n", o.dim(e.Hint))
	}
	if e.File != "" {
		o.printf("  %s\n", o.dim("see "+e.File))
	}
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}
