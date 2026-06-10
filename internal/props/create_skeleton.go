package props

import (
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// BuildCreateSkeleton emits a YAML document seeding a create. Active
// (uncommented) properties come first — required, then create-only, then
// defaulted — each filled with its schema default or a typed placeholder and
// tagged with its category; create-only properties are surfaced even when not
// required (they can only be set at creation). The remaining optional writable
// properties follow as commented-out lines. Read-only properties are excluded.
// Each property is preceded by comment lines describing its constraints
// (allowed values, numeric range, string length/pattern) when the schema
// declares them. Output is deterministic (names sorted within each group) so
// the editor seed is stable.
func BuildCreateSkeleton(s CreateSchema) string {
	required := setOf(s.Required)
	createOnly := setOf(s.CreateOnly)
	reqNames, coNames, defNames, optNames := classifyCreateProperties(s, required, createOnly)

	w := skeletonWriter{schema: s, required: required, createOnly: createOnly}
	for _, name := range reqNames {
		w.emitActive(name)
	}
	for _, name := range coNames {
		w.emitActive(name)
	}
	for _, name := range defNames {
		w.emitActive(name)
	}
	w.emitOptionalBlock(optNames)
	if w.b.Len() == 0 {
		return "# enter the resource properties as YAML\n"
	}
	return w.b.String()
}

// classifyCreateProperties buckets the writable property names by how the
// skeleton presents them — required, create-only, and defaulted are active;
// the rest are commented-out optionals. Read-only properties are dropped.
// Each bucket is sorted so the editor seed stays deterministic.
func classifyCreateProperties(s CreateSchema, required, createOnly map[string]bool) (reqNames, coNames, defNames, optNames []string) {
	readOnly := setOf(s.ReadOnly)
	for name, p := range s.Properties {
		switch {
		case readOnly[name]:
			continue
		case required[name]:
			reqNames = append(reqNames, name)
		case createOnly[name]:
			coNames = append(coNames, name)
		case p.Default != nil:
			defNames = append(defNames, name)
		default:
			optNames = append(optNames, name)
		}
	}
	slices.Sort(reqNames)
	slices.Sort(coNames)
	slices.Sort(defNames)
	slices.Sort(optNames)
	return reqNames, coNames, defNames, optNames
}

// skeletonWriter accumulates the create-skeleton YAML document.
type skeletonWriter struct {
	b          strings.Builder
	schema     CreateSchema
	required   map[string]bool
	createOnly map[string]bool
}

// tag labels an active property with why it is active.
func (w *skeletonWriter) tag(name string, p SchemaProp) string {
	req, co := w.required[name], w.createOnly[name]
	switch {
	case req && co:
		return "required, create-only"
	case req:
		return "required"
	case co:
		// Surfaced active so it's discoverable (create-only can't be set later),
		// but optional — comment it out to take the service default.
		return "create-only, optional, comment out for default value"
	case p.Default != nil:
		return "default"
	default:
		return ""
	}
}

func (w *skeletonWriter) writeHints(p SchemaProp) {
	for _, h := range constraintHints(p) {
		w.b.WriteString("# ")
		w.b.WriteString(h)
		w.b.WriteByte('\n')
	}
}

// emitActive writes one uncommented property, filled with its schema default
// or a typed placeholder and tagged with its category.
func (w *skeletonWriter) emitActive(name string) {
	p := w.schema.Properties[name]
	w.writeHints(p)
	v := p.Default
	if v == nil {
		v = placeholderForType(p.Type)
	}
	text, inline := marshalValueYAML(v)
	tag := w.tag(name, p)
	if inline {
		w.b.WriteString(name)
		w.b.WriteString(": ")
		w.b.WriteString(text)
		if tag != "" {
			w.b.WriteString("  # ")
			w.b.WriteString(tag)
		}
		w.b.WriteByte('\n')
		return
	}
	w.b.WriteString(name)
	w.b.WriteString(":")
	if tag != "" {
		w.b.WriteString("  # ")
		w.b.WriteString(tag)
	}
	w.b.WriteByte('\n')
	for _, line := range strings.Split(text, "\n") {
		w.b.WriteString("  ")
		w.b.WriteString(line)
		w.b.WriteByte('\n')
	}
}

// emitOptionalBlock writes the remaining optional writable properties as
// commented-out lines under a separator.
func (w *skeletonWriter) emitOptionalBlock(optNames []string) {
	if len(optNames) == 0 {
		return
	}
	if w.b.Len() > 0 {
		w.b.WriteByte('\n')
	}
	w.b.WriteString("# --- optional (uncomment to set) ---\n")
	for _, name := range optNames {
		p := w.schema.Properties[name]
		w.writeHints(p)
		text, _ := marshalValueYAML(placeholderForType(p.Type))
		w.b.WriteString("# ")
		w.b.WriteString(name)
		w.b.WriteString(": ")
		w.b.WriteString(text)
		w.b.WriteByte('\n')
	}
}

// constraintHints renders the editing hints for a property as comment lines, in
// a stable order: the full description (word-wrapped, never truncated), then
// allowed values, numeric range, string length, and pattern.
func constraintHints(p SchemaProp) []string {
	hints := descriptionLines(p.Description, 100)
	if len(p.Enum) > 0 {
		hints = append(hints, "allowed: "+joinEnum(p.Enum))
	}
	if p.Minimum != nil || p.Maximum != nil {
		hints = append(hints, "range: "+boundStr(p.Minimum, p.Maximum))
	}
	if p.MinLength != nil || p.MaxLength != nil {
		hints = append(hints, "length: "+lengthStr(p.MinLength, p.MaxLength))
	}
	if p.Pattern != "" {
		hints = append(hints, "pattern: "+truncateHint(oneLine(p.Pattern), 80))
	}
	return hints
}

// joinEnum renders enum values as "a | b | c", capped to a budget so a large
// enum doesn't produce an unwieldy comment line.
func joinEnum(vals []any) string {
	const budget = 72
	var b strings.Builder
	for i, v := range vals {
		s := oneLine(scalarString(v))
		seg := s
		if i > 0 {
			seg = " | " + s
		}
		if i > 0 && b.Len()+len(seg) > budget {
			b.WriteString(" | …")
			break
		}
		b.WriteString(seg)
	}
	return b.String()
}

func boundStr(min, max *float64) string {
	switch {
	case min != nil && max != nil:
		return ">= " + scalarString(*min) + ", <= " + scalarString(*max)
	case min != nil:
		return ">= " + scalarString(*min)
	default:
		return "<= " + scalarString(*max)
	}
}

func lengthStr(min, max *int) string {
	switch {
	case min != nil && max != nil:
		return strconv.Itoa(*min) + ".." + strconv.Itoa(*max) + " chars"
	case min != nil:
		return ">= " + strconv.Itoa(*min) + " chars"
	default:
		return "<= " + strconv.Itoa(*max) + " chars"
	}
}

// descriptionLines renders a (possibly long, multi-line) description as wrapped
// comment-line content — never truncated. Each newline in the source begins a
// new wrapped block; within a block, words are filled to width. Control
// characters are dropped so the text is safe inside a YAML comment.
func descriptionLines(desc string, width int) []string {
	if desc == "" {
		return nil
	}
	var out []string
	for _, seg := range strings.Split(desc, "\n") {
		clean := strings.Map(func(r rune) rune {
			switch {
			case r == '\t' || r == '\r':
				return ' '
			case r < 0x20 || r == 0x7f:
				return -1 // drop other control chars (invalid in YAML)
			default:
				return r
			}
		}, seg)
		out = append(out, wrapWords(clean, width)...)
	}
	return out
}

// wrapWords greedily fills words into lines no wider than width. A single word
// longer than width is left whole on its own line (e.g. a URL) rather than split.
func wrapWords(s string, width int) []string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if len(cur)+1+len(w) > width {
			lines = append(lines, cur)
			cur = w
		} else {
			cur += " " + w
		}
	}
	return append(lines, cur)
}

// oneLine makes s safe for a single YAML comment line: newlines/tabs become
// spaces and other control characters are dropped. Real CFN patterns sometimes
// embed raw control bytes (e.g. a literal NUL inside a "[^\x00-\x7f]" range),
// which are invalid in YAML even inside a comment.
func oneLine(s string) string {
	mapped := strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1 // drop
		default:
			return r
		}
	}, s)
	return strings.TrimSpace(mapped)
}

func truncateHint(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// marshalValueYAML renders v as YAML, reporting whether it fits on one line (a
// scalar or empty collection) versus needing an indented block. Inline-ness keys
// off the value's type, not its line count: a single-key map marshals to one line
// ("Status: Suspended") but must still be emitted as a block under its property.
func marshalValueYAML(v any) (text string, inline bool) {
	b, err := yaml.Marshal(v)
	if err != nil {
		return `""`, true
	}
	s := strings.TrimRight(string(b), "\n")
	switch v.(type) {
	case map[string]any, []any:
		// Composite: inline only when empty (renders as "{}" / "[]").
		return s, s == "{}" || s == "[]"
	default:
		return s, !strings.Contains(s, "\n")
	}
}

// placeholderForType returns an editable zero value for a JSON-schema type.
func placeholderForType(t string) any {
	switch t {
	case "boolean":
		return false
	case "integer", "number":
		return 0
	case "object":
		return map[string]any{}
	case "array":
		return []any{}
	default: // "string" or unknown
		return ""
	}
}
