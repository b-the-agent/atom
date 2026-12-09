package uipreview

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Prop is one prop an element takes.
type Prop struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Enum        []string `json:"enum,omitempty"`
}

// Element is one type a spec can use, as the firmware's renderer draws it.
type Element struct {
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Children    bool     `json:"children,omitempty"`
	Props       []Prop   `json:"props"`
	Events      []string `json:"events,omitempty"`
}

var colorType = "color"

// CommonProps apply to every element.
var CommonProps = []Prop{
	{Name: "width", Type: "number|string", Description: `Pixels, "fill", or a percentage such as "50%". Defaults to the content's width; children of a column stretch to its width.`},
	{Name: "height", Type: "number|string", Description: `Pixels, "fill", or a percentage. Defaults to the content's height.`},
	{Name: "grow", Type: "number", Description: "Share of the parent's leftover space along its direction (column: height, row: width)."},
	{Name: "padding", Type: "number|array", Description: "Inner space: n, [vertical, horizontal], or [top, right, bottom, left]."},
	{Name: "background", Type: colorType, Description: "Fill behind the element, with round corners of radius."},
	{Name: "border", Type: colorType, Description: "1-pixel outline."},
	{Name: "radius", Type: "number", Description: "Corner radius in pixels; defaults to the theme's."},
	{Name: "variant", Type: "string", Description: `"card": surface background, outline and padding. Buttons have their own variants.`},
	{Name: "place", Type: "string", Description: "Inside a stack or pages: fill (default), center, top, bottom, left, right, top-left, top-right, bottom-left, bottom-right."},
	{Name: "disabled", Type: "boolean", Description: "Controls ignore taps and look dimmed."},
}

var (
	labelProp  = Prop{Name: "label", Type: "string", Description: "Text beside or above the control."}
	valueBind  = Prop{Name: "value", Type: "binding", Description: `The value, usually {"$bind": "/name"} so the control reads and writes a state or device variable.`}
	colorProp  = Prop{Name: "color", Type: colorType, Description: "Accent color."}
	sizeText   = Prop{Name: "size", Type: "string|number", Description: "Text size: xs, sm, md (default), lg, xl, xxl, huge (digits only), or pixels.", Enum: []string{"xs", "sm", "md", "lg", "xl", "xxl", "huge"}}
	minProp    = Prop{Name: "min", Type: "number", Description: "Lowest value (default 0)."}
	maxProp    = Prop{Name: "max", Type: "number", Description: "Highest value (default 100)."}
	stepProp   = Prop{Name: "step", Type: "number", Description: "Increment (default 1)."}
	unitProp   = Prop{Name: "unit", Type: "string", Description: "Shown after the value, such as % or °C."}
	formatProp = Prop{Name: "format", Type: "string", Description: `printf-style pattern for the value, such as "%.1f" or "%d min".`}
	gapProp    = Prop{Name: "gap", Type: "number", Description: "Space between children; defaults to the theme's."}
	justify    = Prop{Name: "justify", Type: "string", Description: "Main-axis placement when nothing grows.", Enum: []string{"start", "center", "end", "between", "around"}}
)

// Catalog lists every element type the runtime draws.
var Catalog = []Element{
	{Type: "column", Children: true, Description: "Stacks children top to bottom; children stretch to its width.", Props: []Prop{gapProp, {Name: "align", Type: "string", Description: "Cross-axis alignment (default stretch).", Enum: []string{"start", "center", "end", "stretch"}}, justify}},
	{Type: "row", Children: true, Description: "Lays children left to right, centered vertically. Give text that should take the rest of the row grow: 1.", Props: []Prop{gapProp, {Name: "align", Type: "string", Description: "Cross-axis alignment (default center).", Enum: []string{"start", "center", "end", "stretch"}}, justify}},
	{Type: "grid", Children: true, Description: "Equal columns, filled row by row. With a height or grow, rows spread over it, like a keypad.", Props: []Prop{{Name: "columns", Type: "number", Description: "Number of columns (default 2)."}, gapProp}},
	{Type: "stack", Children: true, Description: "Children on top of each other, positioned by their place prop.", Props: []Prop{}},
	{Type: "pages", Children: true, Description: "Shows one child: the one whose key (or index) equals active. Pair it with a segmented control or buttons that set the same state.", Props: []Prop{{Name: "active", Type: "binding", Description: `Key or index of the child to show, usually {"$state": "/tab"}.`}}},
	{Type: "text", Description: "Text that wraps to its width.", Props: []Prop{{Name: "text", Type: "string|binding", Description: "The text; a binding with format shows a value."}, sizeText, {Name: "color", Type: colorType, Description: "Text color (default fg)."}, {Name: "align", Type: "string", Description: "Horizontal alignment.", Enum: []string{"start", "center", "end"}}, {Name: "wrap", Type: "boolean", Description: "Wrap onto more lines (default true)."}, {Name: "lines", Type: "number", Description: "At most this many lines; the last ends with … when cut."}, {Name: "scroll", Type: "boolean", Description: "One line that scrolls when too long, like a ticker. Good on LED matrices."}}},
	{Type: "icon", Description: "A built-in icon; see icons.", Props: []Prop{{Name: "name", Type: "string", Description: "Icon name from the icons list."}, {Name: "size", Type: "string|number", Description: "sm, md, lg, xl, or pixels (best at 16, 24, 32)."}, {Name: "color", Type: colorType, Description: "Default fg."}}},
	{Type: "image", Description: "A team UI asset, resized and converted for the panel by Atom. Set width and height.", Props: []Prop{{Name: "src", Type: "string", Description: "Asset name (upload with upload_ui_asset)."}, {Name: "fit", Type: "string", Description: "contain (default) or cover.", Enum: []string{"contain", "cover"}}}},
	{Type: "stat", Description: "A reading: small label over a large value and unit, with an optional icon. Use variant card for tiles.", Props: []Prop{labelProp, {Name: "value", Type: "string|binding", Description: "The reading."}, unitProp, {Name: "size", Type: "string|number", Description: "Value text size (default xl)."}, colorProp, {Name: "icon", Type: "string", Description: "Icon name on the left."}, {Name: "icon_color", Type: colorType, Description: "Default muted."}, {Name: "icon_size", Type: "string|number", Description: "Icon size."}}},
	{Type: "progress", Description: "A horizontal bar.", Props: []Prop{{Name: "value", Type: "number|binding", Description: "Current value."}, minProp, maxProp, colorProp, labelProp, {Name: "thickness", Type: "number", Description: "Bar height in pixels."}}},
	{Type: "gauge", Description: "A 270° dial with the value in the middle.", Props: []Prop{{Name: "value", Type: "number|binding", Description: "Current value."}, minProp, maxProp, unitProp, labelProp, colorProp, {Name: "size", Type: "number", Description: "Diameter in pixels (default fits the space, at most 140)."}, {Name: "thickness", Type: "number", Description: "Arc width."}}},
	{Type: "sparkline", Description: "A line chart: the device samples value every interval, or draws fixed data.", Props: []Prop{{Name: "value", Type: "binding", Description: "What to sample."}, {Name: "data", Type: "array", Description: "Fixed numbers to draw instead."}, minProp, maxProp, colorProp, {Name: "interval", Type: "number", Description: "Milliseconds between samples (default 1000)."}, {Name: "points", Type: "number", Description: "Samples kept (default 60, at most 240)."}}},
	{Type: "divider", Description: "A 1-pixel line across a column or down a row.", Props: []Prop{{Name: "color", Type: colorType, Description: "Default line."}}},
	{Type: "spacer", Description: "Empty space: size pixels, or all the leftover space without size.", Props: []Prop{{Name: "size", Type: "number", Description: "Fixed size in pixels."}}},
	{Type: "badge", Description: "A small pill of text.", Props: []Prop{{Name: "text", Type: "string|binding", Description: "The text."}, {Name: "color", Type: colorType, Description: "Pill color (default raised); text turns dark on light colors."}}},
	{Type: "button", Description: "A tappable button with a label and/or icon.", Events: []string{"press", "long_press"}, Props: []Prop{labelProp, {Name: "icon", Type: "string", Description: "Icon name."}, {Name: "icon_size", Type: "string|number", Description: "Icon size."}, {Name: "variant", Type: "string", Description: "secondary (default), primary, ghost, danger.", Enum: []string{"secondary", "primary", "ghost", "danger"}}, colorProp, sizeText}},
	{Type: "toggle", Description: "An on/off switch.", Events: []string{"change"}, Props: []Prop{labelProp, valueBind, colorProp}},
	{Type: "slider", Description: "Drag (or, with keys, select then next/previous) to pick a number.", Events: []string{"change"}, Props: []Prop{labelProp, valueBind, minProp, maxProp, stepProp, unitProp, formatProp, colorProp}},
	{Type: "stepper", Description: "− value + buttons.", Events: []string{"change"}, Props: []Prop{labelProp, valueBind, minProp, maxProp, stepProp, unitProp}},
	{Type: "segmented", Description: "One choice among a few, like tabs.", Events: []string{"change"}, Props: []Prop{{Name: "options", Type: "array", Description: `Strings, or {"value", "label"} objects.`}, valueBind, colorProp}},
	{Type: "generative", Children: true, Description: "A region an agent fills while the user uses it. It lays out like a column. Every press or change inside it reaches Atom as a ui.event (read them with wait_for_screen_events), and the device shows a spinner in it until the agent's next patch arrives (15 s at most).", Props: []Prop{{Name: "placeholder", Type: "string", Description: "Shown while it has no children."}, {Name: "status", Type: "string", Description: `"thinking" shows a spinner.`}, {Name: "prompt", Type: "string", Description: "What the region is for, for the agent that fills it."}, gapProp}},
	{Type: "slot", Description: "Loads the team UI view of this name from Atom and draws it here. Its elements' keys become name/key.", Props: []Prop{{Name: "name", Type: "string", Description: "View name (set_ui_view)."}}},
}

// Actions run on the device when an event fires; on maps an event to one action or a list.
var Actions = map[string]string{
	"set":     `{"action": "set", "path": "/tab", "value": "home"}: sets a state or device variable. "$value" is the event's value.`,
	"toggle":  `{"action": "toggle", "path": "/lamp"}: flips a boolean.`,
	"call":    `{"action": "call", "function": "blink", "arg": "3"}: runs one of the device's functions on the device itself.`,
	"publish": `{"action": "publish", "event": "doorbell/ring", "data": {...}}: publishes an Atom event from the device.`,
	"emit":    `{"action": "emit", "name": "chose_red"}: sends a ui.event to Atom for agents, named name (default the event). Implicit inside generative regions.`,
}

// ThemeKeys are the theme object's keys.
var ThemeKeys = []string{"bg", "surface", "raised", "line", "fg", "muted", "subtle", "accent", "accent_fg", "signal", "warn", "danger", "radius", "padding", "gap", "brightness", "font"}

// ColorNames are the named colors besides the theme's tokens and #rrggbb.
var ColorNames = []string{"white", "black", "red", "orange", "amber", "yellow", "green", "teal", "cyan", "blue", "indigo", "purple", "pink", "gray"}

// MaxSpecBytes bounds a spec so it fits a device's memory with room to spare.
const MaxSpecBytes = 16 << 10

const maxElements = 300

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,48}$`)

func element(kind string) (Element, bool) {
	for _, e := range Catalog {
		if e.Type == kind {
			return e, true
		}
	}
	return Element{}, false
}

// CheckSpec reports what makes spec unusable (errors) and what is probably a mistake
// (warnings). It checks structure and names; Render reports what does not fit.
func CheckSpec(raw json.RawMessage) (errs, warnings []string) {
	if len(raw) > MaxSpecBytes {
		return []string{fmt.Sprintf("spec is %d bytes; a device takes at most %d", len(raw), MaxSpecBytes)}, nil
	}
	var spec struct {
		Root     string                    `json:"root"`
		Elements map[string]map[string]any `json:"elements"`
		State    any                       `json:"state"`
		Theme    map[string]any            `json:"theme"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return []string{"spec must be a JSON object with root, elements, and optional state and theme: " + err.Error()}, nil
	}
	if spec.Elements == nil {
		return []string{"spec needs an elements object"}, nil
	}
	if len(spec.Elements) > maxElements {
		errs = append(errs, fmt.Sprintf("spec has %d elements; at most %d", len(spec.Elements), maxElements))
	}
	if _, ok := spec.Elements[spec.Root]; !ok {
		errs = append(errs, fmt.Sprintf("root %q is not an element", spec.Root))
	}
	if spec.State != nil {
		if _, ok := spec.State.(map[string]any); !ok {
			errs = append(errs, "state must be an object")
		}
	}
	for k := range spec.Theme {
		if !slices.Contains(ThemeKeys, k) {
			warnings = append(warnings, fmt.Sprintf("theme.%s is not a theme key (%s)", k, strings.Join(ThemeKeys, ", ")))
		}
	}

	keys := make([]string, 0, len(spec.Elements))
	for k := range spec.Elements {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parents := map[string]string{}
	for _, key := range keys {
		el := spec.Elements[key]
		if !keyPattern.MatchString(key) {
			errs = append(errs, fmt.Sprintf("element key %q must be 1 to 48 letters, digits, _ . : or -", key))
		}
		kind, _ := el["type"].(string)
		def, known := element(kind)
		if !known {
			errs = append(errs, fmt.Sprintf("%s: unknown type %q; use one of %s", key, kind, typeNames()))
			continue
		}
		for field := range el {
			if !slices.Contains([]string{"type", "props", "children", "visible", "on"}, field) {
				warnings = append(warnings, fmt.Sprintf("%s: %q is ignored; elements take type, props, children, visible and on", key, field))
			}
		}
		if props, ok := el["props"].(map[string]any); ok {
			for name, value := range props {
				if !hasProp(def, name) {
					warnings = append(warnings, fmt.Sprintf("%s: %s takes no prop %q", key, kind, name))
				}
				checkBinding(key+".props."+name, value, &errs)
				if name == "icon" || (kind == "icon" && name == "name") {
					if icon, ok := value.(string); ok && !slices.Contains(Icons, icon) {
						warnings = append(warnings, fmt.Sprintf("%s: no icon named '%s'", key, icon))
					}
				}
			}
		} else if el["props"] != nil {
			errs = append(errs, key+": props must be an object")
		}
		if children, ok := el["children"].([]any); ok {
			if !def.Children && kind != "slot" {
				warnings = append(warnings, fmt.Sprintf("%s: a %s does not draw children", key, kind))
			}
			for _, c := range children {
				child, ok := c.(string)
				if !ok {
					errs = append(errs, key+": children must be element keys")
					continue
				}
				if _, exists := spec.Elements[child]; !exists {
					errs = append(errs, fmt.Sprintf("%s: child %q is not an element", key, child))
					continue
				}
				if other, taken := parents[child]; taken {
					errs = append(errs, fmt.Sprintf("%q is a child of both %s and %s; an element has one parent", child, other, key))
				}
				parents[child] = key
			}
		} else if el["children"] != nil {
			errs = append(errs, key+": children must be an array of element keys")
		}
		if on, ok := el["on"].(map[string]any); ok {
			for event, handler := range on {
				if !slices.Contains(def.Events, event) && event != "press" && event != "long_press" && event != "back" {
					warnings = append(warnings, fmt.Sprintf("%s: a %s has no %q event", key, kind, event))
				}
				checkActions(key+".on."+event, handler, &errs, &warnings)
			}
		}
		checkBinding(key+".visible", el["visible"], &errs)
	}
	if _, taken := parents[spec.Root]; taken {
		errs = append(errs, fmt.Sprintf("root %q cannot also be a child", spec.Root))
	}
	if len(errs) == 0 {
		// Every element hangs off the root exactly once, so a walk from it finds cycles.
		seen := map[string]bool{}
		var walk func(string, int) bool
		walk = func(key string, depth int) bool {
			if seen[key] || depth > 24 {
				return false
			}
			seen[key] = true
			children, _ := spec.Elements[key]["children"].([]any)
			for _, c := range children {
				if !walk(c.(string), depth+1) {
					return false
				}
			}
			return true
		}
		if !walk(spec.Root, 0) {
			errs = append(errs, "elements form a cycle or nest deeper than 24 levels")
		}
		for _, key := range keys {
			if !seen[key] {
				warnings = append(warnings, fmt.Sprintf("%s is not under the root and is not drawn", key))
			}
		}
	}
	return errs, warnings
}

func hasProp(def Element, name string) bool {
	for _, p := range append(def.Props, CommonProps...) {
		if p.Name == name {
			return true
		}
	}
	return false
}

func typeNames() string {
	names := make([]string, len(Catalog))
	for i, e := range Catalog {
		names[i] = e.Type
	}
	return strings.Join(names, ", ")
}

func checkBinding(where string, v any, errs *[]string) {
	obj, ok := v.(map[string]any)
	if !ok {
		return
	}
	for _, k := range []string{"$state", "$bind"} {
		if p, present := obj[k]; present {
			path, ok := p.(string)
			if !ok || !strings.HasPrefix(path, "/") {
				*errs = append(*errs, fmt.Sprintf("%s: %s must be a path such as \"/name\"", where, k))
			}
		}
	}
}

func checkActions(where string, v any, errs, warnings *[]string) {
	list, ok := v.([]any)
	if !ok {
		list = []any{v}
	}
	for _, a := range list {
		action, ok := a.(map[string]any)
		if !ok {
			*errs = append(*errs, where+": an action is an object such as {\"action\": \"set\", ...}")
			continue
		}
		name, _ := action["action"].(string)
		switch name {
		case "set", "toggle":
			if p, _ := action["path"].(string); !strings.HasPrefix(p, "/") {
				*errs = append(*errs, where+": "+name+" needs a path such as \"/name\"")
			}
		case "call":
			if f, _ := action["function"].(string); f == "" {
				*errs = append(*errs, where+": call needs a function")
			}
		case "publish":
			if e, _ := action["event"].(string); e == "" {
				*errs = append(*errs, where+": publish needs an event")
			}
		case "emit":
		default:
			*warnings = append(*warnings, fmt.Sprintf("%s: %q is not a built-in action; it runs only if the firmware registers it with screen.onAction", where, name))
		}
	}
}

// Guide explains specs, bindings, design per panel and the agent workflow, for agents.
//
//go:embed guide.md
var Guide string
