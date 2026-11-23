package spec

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/derr"
)

// The spec is first parsed into a generic tree (maps, slices, scalars) and then decoded into the typed structs
// by this small reflection-based decoder. Doing it ourselves (instead of a strict YAML/JSON decoder) means every
// problem gets a precise field path and all problems are reported together, not just the first.

// nodeDecoder lets a type decode itself from the generic tree (for fields with more than one accepted shape).
type nodeDecoder interface {
	decodeNode(d *decoder, v any, path string)
}

type decoder struct {
	errs derr.List
}

func (d *decoder) fail(path string, format string, args ...any) {
	d.errs = append(d.errs, derr.New(derr.SpecInvalidField, format, args...).WithPath(path))
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func index(path string, i int) string { return fmt.Sprintf("%s[%d]", path, i) }

// describe names a generic value's type for error messages.
func describe(v any) string {
	switch v.(type) {
	case nil:
		return "nothing"
	case string:
		return "text"
	case bool:
		return "true/false"
	case map[string]any:
		return "a map"
	case []any:
		return "a list"
	default:
		if _, ok := toFloat(v); ok {
			return "a number"
		}
		return fmt.Sprintf("%T", v)
	}
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	case float32:
		return float64(n), true
	}
	return 0, false
}

// value decodes v into rv.
func (d *decoder) value(v any, rv reflect.Value, path string) {
	if rv.CanAddr() {
		if nd, ok := rv.Addr().Interface().(nodeDecoder); ok {
			nd.decodeNode(d, v, path)
			return
		}
	}
	if v == nil {
		return // null leaves the zero value
	}
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			rv.Set(reflect.New(rv.Type().Elem()))
		}
		d.value(v, rv.Elem(), path)
	case reflect.Struct:
		m, ok := v.(map[string]any)
		if !ok {
			d.fail(path, "expected a map of fields, got %s", describe(v))
			return
		}
		d.fields(m, rv, path, nil)
	case reflect.Slice:
		arr, ok := v.([]any)
		if !ok {
			d.fail(path, "expected a list, got %s", describe(v))
			return
		}
		out := reflect.MakeSlice(rv.Type(), len(arr), len(arr))
		for i, item := range arr {
			d.value(item, out.Index(i), index(path, i))
		}
		rv.Set(out)
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok {
			d.fail(path, "expected a map, got %s", describe(v))
			return
		}
		out := reflect.MakeMapWithSize(rv.Type(), len(m))
		for _, k := range sortedKeys(m) {
			elem := reflect.New(rv.Type().Elem()).Elem()
			d.value(m[k], elem, join(path, k))
			out.SetMapIndex(reflect.ValueOf(k), elem)
		}
		rv.Set(out)
	case reflect.String:
		switch s := v.(type) {
		case string:
			rv.SetString(s)
		case bool, map[string]any, []any:
			d.fail(path, "expected text, got %s", describe(v))
		default:
			if f, ok := toFloat(v); ok { // `title: 2026` is fine as text
				rv.SetString(strconv.FormatFloat(f, 'f', -1, 64))
				return
			}
			d.fail(path, "expected text, got %s", describe(v))
		}
	case reflect.Int, reflect.Int64, reflect.Int32:
		f, ok := toFloat(v)
		if !ok || f != math.Trunc(f) {
			d.fail(path, "expected a whole number, got %s", describe(v))
			return
		}
		rv.SetInt(int64(f))
	case reflect.Float64, reflect.Float32:
		f, ok := toFloat(v)
		if !ok {
			d.fail(path, "expected a number, got %s", describe(v))
			return
		}
		rv.SetFloat(f)
	case reflect.Bool:
		b, ok := v.(bool)
		if !ok {
			d.fail(path, "expected true or false, got %s", describe(v))
			return
		}
		rv.SetBool(b)
	default:
		d.fail(path, "unsupported field type %s", rv.Type())
	}
}

// fieldMap returns the YAML-named fields of a struct value, following `,inline` embedded structs.
func fieldMap(rv reflect.Value, into map[string]reflect.Value) {
	t := rv.Type()
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("yaml")
		name, opts, _ := strings.Cut(tag, ",")
		if name == "-" {
			continue
		}
		if opts == "inline" {
			fieldMap(rv.Field(i), into)
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name[:1]) + f.Name[1:]
		}
		into[name] = rv.Field(i)
	}
}

// fields decodes map m into struct rv. Keys in skip are ignored (the caller handled them).
func (d *decoder) fields(m map[string]any, rv reflect.Value, path string, skip map[string]bool) {
	known := map[string]reflect.Value{}
	fieldMap(rv, known)
	for _, k := range sortedKeys(m) {
		if skip[k] {
			continue
		}
		f, ok := known[k]
		if !ok {
			d.unknown(path, k, keysOf(known))
			continue
		}
		d.value(m[k], f, join(path, k))
	}
}

func (d *decoder) unknown(path, key string, allowed []string) {
	e := derr.New(derr.SpecUnknownField, "unknown field %q", key).WithPath(join(path, key))
	if s := suggest(key, allowed); s != "" {
		e.WithHint("Did you mean %q?", s)
	} else {
		e.WithHint("Allowed fields here: %s.", strings.Join(allowed, ", "))
	}
	d.errs = append(d.errs, e)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func keysOf(m map[string]reflect.Value) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// suggest returns the allowed key closest to key (edit distance ≤ 2, case-insensitive), or "".
func suggest(key string, allowed []string) string {
	best, bestD := "", 3
	for _, a := range allowed {
		if dist := levenshtein(strings.ToLower(key), strings.ToLower(a)); dist < bestD {
			best, bestD = a, dist
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// ---- types with more than one accepted shape ----

// decodeNode accepts "provider:name", a bare name, or a map.
func (v *Voice) decodeNode(d *decoder, node any, path string) {
	switch n := node.(type) {
	case nil:
	case string:
		*v = ParseVoice(n)
	case map[string]any:
		d.fields(n, reflect.ValueOf(v).Elem(), path, nil)
	default:
		d.fail(path, "expected a voice name like \"kokoro:af_heart\" or a map, got %s", describe(node))
	}
}

// ParseVoice parses "provider:name" or a bare name. A bare name with a dash (piper style, "en_US-lessac-medium")
// selects piper; anything else selects kokoro.
func ParseVoice(s string) Voice {
	if p, n, ok := strings.Cut(s, ":"); ok {
		return Voice{Provider: p, Name: n}
	}
	if strings.Contains(s, "-") {
		return Voice{Provider: "piper", Name: s}
	}
	return Voice{Provider: "kokoro", Name: s}
}

// decodeNode accepts a plain string or {text, at, style}.
func (b *Bullet) decodeNode(d *decoder, node any, path string) {
	if s, ok := node.(string); ok {
		b.Text = s
		return
	}
	m, ok := node.(map[string]any)
	if !ok {
		d.fail(path, "expected text or a map with text, got %s", describe(node))
		return
	}
	d.fields(m, reflect.ValueOf(b).Elem(), path, nil)
}

// decodeNode accepts a number (fraction of narration) or {sentence: n}.
func (a *At) decodeNode(d *decoder, node any, path string) {
	if f, ok := toFloat(node); ok {
		a.Fraction = &f
		return
	}
	m, ok := node.(map[string]any)
	if !ok {
		d.fail(path, "expected a number between 0 and 1, or {sentence: n}, got %s", describe(node))
		return
	}
	d.fields(m, reflect.ValueOf(a).Elem(), path, nil)
}

var targetKeys = []string{"testId", "role", "name", "text", "label", "selector", "exact", "frame", "nth"}

// stepExtras lists the non-target keys each map-shaped step kind accepts.
var stepExtras = map[string][]string{
	StepGoto:       {"url", "waitUntil"},
	StepWaitFor:    {"timeout", "state"},
	StepClick:      {"button"},
	StepHover:      {},
	StepType:       {"text", "textFromEnv", "submit", "clear"},
	StepPress:      {"key"},
	StepScroll:     {"by", "to"},
	StepScreenshot: {"name"},
	StepHighlight:  {"seconds"},
}

// stepHasTarget lists kinds whose map form includes target fields.
var stepHasTarget = map[string]bool{StepWaitFor: true, StepClick: true, StepHover: true, StepType: true,
	StepPress: true, StepHighlight: true}

// decodeNode decodes a single-key map like {click: {testId: x}} or {pause: 2}.
func (s *Step) decodeNode(d *decoder, node any, path string) {
	m, ok := node.(map[string]any)
	if !ok || len(m) != 1 {
		d.fail(path, "a step is a single-key map like `- click: {testId: save}`, got %s", describe(node))
		return
	}
	var kind string
	var val any
	for k, v := range m {
		kind, val = k, v
	}
	s.Kind = kind
	p := join(path, kind)
	known := false
	for _, k := range StepKinds {
		if k == kind {
			known = true
		}
	}
	if !known {
		e := derr.New(derr.SpecInvalidField, "unknown step %q", kind).WithPath(p)
		if sg := suggest(kind, StepKinds); sg != "" {
			e.WithHint("Did you mean %q?", sg)
		} else {
			e.WithHint("Steps: %s.", strings.Join(StepKinds, ", "))
		}
		d.errs = append(d.errs, e)
		return
	}
	switch kind {
	case StepGoto:
		if str, ok := val.(string); ok {
			s.URL = str
			return
		}
	case StepPress:
		if str, ok := val.(string); ok {
			s.Key = str
			return
		}
	case StepPause:
		f, ok := toFloat(val)
		if !ok {
			d.fail(p, "expected seconds, got %s", describe(val))
			return
		}
		s.Seconds = f
		return
	case StepMark:
		str, ok := val.(string)
		if !ok {
			d.fail(p, "expected a mark name, got %s", describe(val))
			return
		}
		s.Name = str
		return
	case StepScreenshot:
		switch v := val.(type) {
		case bool, nil:
			return
		case string:
			s.Name = v
			return
		}
	}
	vm, ok := val.(map[string]any)
	if !ok {
		d.fail(p, "expected a map for %s, got %s", kind, describe(val))
		return
	}
	d.stepMap(s, kind, vm, p)
}

func (d *decoder) stepMap(s *Step, kind string, vm map[string]any, p string) {
	extras := map[string]bool{}
	for _, k := range stepExtras[kind] {
		extras[k] = true
	}
	allowed := append([]string{}, stepExtras[kind]...)
	if stepHasTarget[kind] {
		allowed = append(allowed, targetKeys...)
	}
	targetMap := map[string]any{}
	for _, k := range sortedKeys(vm) {
		v := vm[k]
		switch {
		case kind == StepType && k == "text":
			str, ok := v.(string)
			if !ok {
				d.fail(join(p, k), "expected the text to type, got %s", describe(v))
				continue
			}
			s.Text = str
		case kind == StepScreenshot && k == "name":
			str, _ := v.(string)
			s.Name = str
		case extras[k]:
			one := map[string]any{k: v}
			d.fields(one, reflect.ValueOf(s).Elem(), p, nil)
		case stepHasTarget[kind] && contains(targetKeys, k):
			targetMap[k] = v
		default:
			sort.Strings(allowed)
			d.unknown(p, k, allowed)
		}
	}
	if len(targetMap) > 0 {
		s.Target = &Target{}
		d.fields(targetMap, reflect.ValueOf(s.Target).Elem(), p, nil)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
