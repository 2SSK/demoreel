package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"

	"github.com/2SSK/demoreel/internal/derr"
)

// Result is a loaded spec plus every problem found. Spec is nil only when the file could not be parsed.
type Result struct {
	Spec     *Spec
	Problems derr.List
}

// LoadFile reads, decodes, defaults and validates a spec file.
func LoadFile(path string) Result {
	data, err := os.ReadFile(path) //nolint:gosec // path comes from the user
	if err != nil {
		e := derr.New(derr.SpecFileMissing, "can't read spec: %v", err).WithHint("Check the path.")
		return Result{Problems: derr.List{e}}
	}
	abs, _ := filepath.Abs(path)
	return Load(data, abs)
}

// Load decodes, defaults and validates spec bytes (YAML or JSON). file is used for relative paths and positions.
func Load(data []byte, file string) Result {
	file2, err := parser.ParseBytes(data, 0)
	if err != nil {
		e := derr.New(derr.SpecParse, "%s", strings.TrimSpace(yaml.FormatError(err, false, false))).
			WithHint("Fix the YAML/JSON syntax at the position shown.")
		if line, col, ok := errorPosition(err); ok {
			e.Line, e.Column = line, col
		}
		return Result{Problems: derr.List{e}}
	}
	var tree any
	if err := yaml.UnmarshalWithOptions(data, &tree, yaml.UseOrderedMap()); err != nil {
		return Result{Problems: derr.List{derr.New(derr.SpecParse, "%v", err)}}
	}
	tree = plain(tree)
	d := &decoder{}
	s := &Spec{File: file, Dir: filepath.Dir(file)}
	if _, ok := tree.(map[string]any); !ok {
		d.fail("", "the spec must be a map with title and chapters, got %s", describe(tree))
	} else {
		d.value(tree, reflect.ValueOf(s).Elem(), "")
	}
	problems := d.errs
	ApplyDefaults(s)
	problems = append(problems, Validate(s)...)
	annotate(problems, s, file2)
	return Result{Spec: s, Problems: problems}
}

// plain converts the ordered maps from the YAML decoder into map[string]any (keys kept as text).
func plain(v any) any {
	switch n := v.(type) {
	case yaml.MapSlice:
		m := make(map[string]any, len(n))
		for _, item := range n {
			m[fmt.Sprint(item.Key)] = plain(item.Value)
		}
		return m
	case map[string]any:
		for k, x := range n {
			n[k] = plain(x)
		}
		return n
	case []any:
		for i, x := range n {
			n[i] = plain(x)
		}
		return n
	}
	return v
}

var chapterPath = regexp.MustCompile(`^chapters\[(\d+)\]`)

// annotate fills chapter ids and line/column positions on each problem from its path.
func annotate(problems derr.List, s *Spec, f *ast.File) {
	for _, p := range problems {
		if m := chapterPath.FindStringSubmatch(p.Path); m != nil {
			i, _ := strconv.Atoi(m[1])
			idx := i
			p.ChapterIndex = &idx
			if i < len(s.Chapters) && p.Chapter == "" {
				p.Chapter = s.Chapters[i].ID
			}
		}
		if p.Line == 0 && p.Path != "" && f != nil {
			p.Line, p.Column = position(f, p.Path)
		}
	}
}

var safeKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// position finds the line/column of a field path, walking up to the nearest parent that exists.
func position(f *ast.File, path string) (int, int) {
	parts := splitPath(path)
	for n := len(parts); n > 0; n-- {
		yp := "$"
		ok := true
		for _, part := range parts[:n] {
			if strings.HasPrefix(part, "[") {
				yp += part
				continue
			}
			if !safeKey.MatchString(part) {
				ok = false
				break
			}
			yp += "." + part
		}
		if !ok {
			continue
		}
		p, err := yaml.PathString(yp)
		if err != nil {
			continue
		}
		node, err := p.FilterFile(f)
		if err != nil || node == nil || node.GetToken() == nil {
			continue
		}
		pos := node.GetToken().Position
		return pos.Line, pos.Column
	}
	return 0, 0
}

// splitPath turns "chapters[2].slide.cards[0].title" into ["chapters", "[2]", "slide", "cards", "[0]", "title"].
func splitPath(path string) []string {
	var out []string
	for _, seg := range strings.Split(path, ".") {
		for seg != "" {
			i := strings.Index(seg, "[")
			switch {
			case i == 0:
				j := strings.Index(seg, "]")
				if j < 0 {
					out = append(out, seg)
					seg = ""
					continue
				}
				out = append(out, seg[:j+1])
				seg = seg[j+1:]
			case i > 0:
				out = append(out, seg[:i])
				seg = seg[i:]
			default:
				out = append(out, seg)
				seg = ""
			}
		}
	}
	return out
}

var linePos = regexp.MustCompile(`\[(\d+):(\d+)\]`)

func errorPosition(err error) (int, int, bool) {
	m := linePos.FindStringSubmatch(err.Error())
	if m == nil {
		return 0, 0, false
	}
	l, _ := strconv.Atoi(m[1])
	c, _ := strconv.Atoi(m[2])
	return l, c, true
}

// Resolve returns p relative to the spec folder (absolute paths are kept).
func (s *Spec) Resolve(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(s.Dir, p)
}
