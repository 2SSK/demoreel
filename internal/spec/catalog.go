package spec

// LayoutInfo describes a slide layout for agents (MCP list_layouts) and the skill.
type LayoutInfo struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Fields      map[string]string `json:"fields"`
	Limits      map[string]int    `json:"limits,omitempty"`
	Example     map[string]any    `json:"example"`
}

// Catalog lists every slide layout with its fields, limits and a valid example.
var Catalog = []LayoutInfo{
	{Name: LayoutTitle, Description: "Opening slide: big heading, subtitle, tag pills, optional bar motif.",
		Fields: map[string]string{"heading": "required", "kicker": "small caps line above", "subtitle": "one line",
			"tags": "list of short pills", "motif": "bars | none (default bars)"},
		Example: map[string]any{"layout": "title", "kicker": "Product tour", "heading": "Acme Reports",
			"subtitle": "Answers in plain words", "tags": []string{"Reports", "Dashboards"}}},
	{Name: LayoutBullets, Description: "Short lines revealed one by one, with an optional note or image on the right.",
		Fields: map[string]string{"bullets": "1–6 strings or {text, at}", "aside": "{text} or {image: path}"},
		Limits: map[string]int{"bullets": 6, "bulletChars": 110},
		Example: map[string]any{"layout": "bullets", "kicker": "Why", "heading": "What changed",
			"bullets": []string{"Reports take seconds", "One source of truth", "Every number is traceable"}}},
	{Name: LayoutCards, Description: "2–4 cards side by side; each can end with a green 'then' line (before → after).",
		Fields: map[string]string{"cards": "1–4 of {tag, title, body, then, color: c1..c4, at}"},
		Limits: map[string]int{"cards": 4, "bodyChars": 160},
		Example: map[string]any{"layout": "cards", "kicker": "Why we built it", "heading": "Three problems",
			"cards": []map[string]any{{"title": "Reports took a day", "body": "Exported and pasted by hand.", "then": "Now: seconds"},
				{"title": "Numbers didn't match", "then": "Now: one source", "color": "c2"}}}},
	{Name: LayoutSteps, Description: "A numbered left-to-right process.",
		Fields: map[string]string{"steps": "2–5 of {title, body, at}"}, Limits: map[string]int{"steps": 5},
		Example: map[string]any{"layout": "steps", "heading": "How it works",
			"steps": []map[string]any{{"title": "Ask", "body": "Type a question."}, {"title": "Chart", "body": "Get a chart."}}}},
	{Name: LayoutStats, Description: "Up to four big numbers that count up as they appear.",
		Fields: map[string]string{"stats": "1–4 of {value: \"92%\", label, delta, at}"}, Limits: map[string]int{"stats": 4},
		Example: map[string]any{"layout": "stats", "heading": "Results",
			"stats": []map[string]any{{"value": "92%", "label": "Answered"}, {"value": "1.8s", "label": "Median time"}}}},
	{Name: LayoutCode, Description: "A dark code block with line highlights stepping through.",
		Fields: map[string]string{"code": "required, ≤ 18 lines", "language": "for the record", "highlight": "list of {lines: \"3-5\", at}"},
		Limits: map[string]int{"lines": 18},
		Example: map[string]any{"layout": "code", "heading": "One spec", "code": "title: Demo\nchapters:\n  - id: intro",
			"highlight": []map[string]any{{"lines": "2-3"}}}},
	{Name: LayoutDiagram, Description: "Boxes and arrows laid out by rank (left→right or top→bottom).",
		Fields: map[string]string{"nodes": "{id, label, group: c1..c4, rank}", "edges": "{from, to, label, flow: true for animated}",
			"direction": "LR | TB"}, Limits: map[string]int{"nodes": 12},
		Example: map[string]any{"layout": "diagram", "heading": "How the parts fit",
			"nodes": []map[string]any{{"id": "app", "label": "Web app"}, {"id": "api", "label": "API"}},
			"edges": []map[string]any{{"from": "app", "to": "api", "label": "HTTPS"}}}},
	{Name: LayoutImage, Description: "A screenshot or picture with a caption.",
		Fields:  map[string]string{"src": "png/jpg/webp/svg path relative to the spec", "caption": "one line", "fit": "contain | cover"},
		Example: map[string]any{"layout": "image", "heading": "The dashboard", "src": "assets/dashboard.png", "caption": "Live data"}},
	{Name: LayoutHTML, Description: "Escape hatch: your own markup; theme CSS variables and classes (card, tag, grid) are available.",
		Fields:  map[string]string{"html": "markup; elements with data-at=\"0.4\" reveal at that fraction of the narration", "css": "extra CSS"},
		Example: map[string]any{"layout": "html", "heading": "Custom", "html": "<div class=\"card\" data-at=\"0.2\"><h2>Hi</h2></div>"}},
}
