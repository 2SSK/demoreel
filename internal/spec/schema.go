package spec

import (
	"github.com/invopop/jsonschema"
)

// JSONSchema returns the JSON Schema of the spec, for editors and agents.
func JSONSchema() *jsonschema.Schema {
	r := &jsonschema.Reflector{FieldNameTag: "json", ExpandedStruct: true, DoNotReference: false}
	s := r.Reflect(&Spec{})
	s.Title = "demoreel spec"
	s.Description = "One spec in: a narrated demo video, a slide deck and a player page. See docs/BS.md."
	return s
}

// JSONSchema describes the string-or-map forms of a voice.
func (Voice) JSONSchema() *jsonschema.Schema {
	obj := &jsonschema.Schema{Type: "object", Properties: jsonschema.NewProperties(), AdditionalProperties: jsonschema.FalseSchema}
	for _, k := range []string{"provider", "name", "model"} {
		obj.Properties.Set(k, &jsonschema.Schema{Type: "string"})
	}
	for _, k := range []string{"speed", "sentenceGap", "paragraphGap", "loudness", "stability", "style"} {
		obj.Properties.Set(k, &jsonschema.Schema{Type: "number"})
	}
	return &jsonschema.Schema{OneOf: []*jsonschema.Schema{
		{Type: "string", Description: `"provider:name", e.g. "kokoro:af_heart" or "piper:en_US-lessac-medium"`}, obj}}
}

// JSONSchema describes the number-or-sentence forms of At.
func (At) JSONSchema() *jsonschema.Schema {
	obj := &jsonschema.Schema{Type: "object", Properties: jsonschema.NewProperties(), Required: []string{"sentence"}}
	obj.Properties.Set("sentence", &jsonschema.Schema{Type: "integer", Minimum: "1"})
	return &jsonschema.Schema{OneOf: []*jsonschema.Schema{
		{Type: "number", Minimum: "0", Maximum: "1", Description: "fraction of the narration"}, obj}}
}

// JSONSchema describes the string-or-map forms of a bullet.
func (Bullet) JSONSchema() *jsonschema.Schema {
	obj := &jsonschema.Schema{Type: "object", Properties: jsonschema.NewProperties(), Required: []string{"text"}}
	obj.Properties.Set("text", &jsonschema.Schema{Type: "string"})
	obj.Properties.Set("at", &jsonschema.Schema{})
	obj.Properties.Set("style", &jsonschema.Schema{Type: "string", Enum: []any{"rise", "pop"}})
	return &jsonschema.Schema{OneOf: []*jsonschema.Schema{{Type: "string"}, obj}}
}

// JSONSchema describes a browser step: a single-key map.
func (Step) JSONSchema() *jsonschema.Schema {
	target := func(extra ...string) *jsonschema.Schema {
		s := &jsonschema.Schema{Type: "object", Properties: jsonschema.NewProperties()}
		for _, k := range append(append([]string{}, targetKeys...), extra...) {
			typ := "string"
			switch k {
			case "exact", "submit", "clear":
				typ = "boolean"
			case "nth":
				typ = "integer"
			case "timeout", "seconds", "by":
				typ = "number"
			}
			s.Properties.Set(k, &jsonschema.Schema{Type: typ})
		}
		return s
	}
	props := jsonschema.NewProperties()
	props.Set(StepGoto, &jsonschema.Schema{OneOf: []*jsonschema.Schema{{Type: "string"}, target("url", "waitUntil")}})
	props.Set(StepWaitFor, target("timeout", "state"))
	props.Set(StepClick, target("button"))
	props.Set(StepHover, target())
	props.Set(StepType, target("textFromEnv", "submit", "clear"))
	props.Set(StepPress, &jsonschema.Schema{OneOf: []*jsonschema.Schema{{Type: "string"}, target("key")}})
	props.Set(StepScroll, &jsonschema.Schema{Type: "object", Description: "{by: pixels} or {to: target}"})
	props.Set(StepPause, &jsonschema.Schema{Type: "number", Minimum: "0", Maximum: "30"})
	props.Set(StepScreenshot, &jsonschema.Schema{OneOf: []*jsonschema.Schema{{Type: "boolean"}, {Type: "string"}, target("name")}})
	props.Set(StepHighlight, target("seconds"))
	props.Set(StepMark, &jsonschema.Schema{Type: "string"})
	one, zero := uint64(1), uint64(1)
	return &jsonschema.Schema{Type: "object", Properties: props, MinProperties: &zero, MaxProperties: &one,
		AdditionalProperties: jsonschema.FalseSchema, Description: "one step, e.g. {click: {testId: save}}"}
}
