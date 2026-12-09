package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const (
	MaxDashboardSpecBytes = 256 << 10
	maxDashboardElements  = 500
)

// DashboardSpec is the part of a json-render spec Atom checks. The console's
// catalog owns component types and props, and plugins add types at runtime,
// so the server checks only the tree's shape and what it refers to.
type DashboardSpec struct {
	Root     string                      `json:"root"`
	Elements map[string]DashboardElement `json:"elements"`
}

type DashboardElement struct {
	Type     string              `json:"type"`
	Children []string            `json:"children"`
	Slots    map[string][]string `json:"slots"`
}

// DashboardRefs is what a spec lets a viewer reach on one device. A published
// dashboard exposes these and nothing else.
type DashboardRefs struct {
	// Components it shows and controls, and Variables it reads.
	Components map[string]bool
	Variables  map[string]bool
	// Functions maps each function a button calls to the arguments it passes;
	// Controlled holds the functions of shown components, which take any argument.
	Functions  map[string]map[string]bool
	Controlled map[string]bool
	Settable   map[string]bool
	// Events holds the event names whose latest publish from this device it shows.
	Events map[string]bool
}

// CanCall reports whether the spec reaches fn with arg.
func (r *DashboardRefs) CanCall(fn, arg string) bool {
	return r.Controlled[fn] || r.Functions[fn][arg]
}

const (
	ActionCallFunction = "atom.callFunction"
	ActionSetVariable  = "atom.setVariable"
)

// CheckDashboardSpec returns why a spec can't be saved, or nil.
func CheckDashboardSpec(raw map[string]any) []string {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return []string{"The spec is not valid JSON."}
	}
	if len(encoded) > MaxDashboardSpecBytes {
		return []string{fmt.Sprintf("The spec is larger than %d KB.", MaxDashboardSpecBytes>>10)}
	}
	if len(raw) == 0 {
		return nil
	}

	var spec DashboardSpec
	if err := json.Unmarshal(encoded, &spec); err != nil {
		return []string{"The spec must have a root key and an elements map of {type, props, children}."}
	}

	problems := checkTheme(raw["theme"])
	if len(spec.Elements) > maxDashboardElements {
		return []string{fmt.Sprintf("A dashboard holds at most %d elements.", maxDashboardElements)}
	}
	if _, ok := spec.Elements[spec.Root]; !ok {
		problems = append(problems, fmt.Sprintf("The root %q is not an element.", spec.Root))
	}
	for key, el := range spec.Elements {
		if el.Type == "" {
			problems = append(problems, fmt.Sprintf("Element %q has no type.", key))
		}
		for _, child := range el.childKeys() {
			if _, ok := spec.Elements[child]; !ok {
				problems = append(problems, fmt.Sprintf("Element %q lists a missing child %q.", key, child))
			}
		}
	}
	if len(problems) > 0 {
		return problems
	}

	// Each element has one parent, and every element hangs off the root. That
	// rules out loops, and elements that never render but would still grant
	// their devices to a published page.
	parents := map[string]string{}
	for key, el := range spec.Elements {
		for _, child := range el.childKeys() {
			if p, ok := parents[child]; ok && p != key {
				problems = append(problems, fmt.Sprintf("Element %q has two parents, %q and %q.", child, p, key))
			}
			parents[child] = key
		}
	}
	reached := map[string]bool{}
	var visit func(key string)
	visit = func(key string) {
		if reached[key] {
			return
		}
		reached[key] = true
		for _, child := range spec.Elements[key].childKeys() {
			visit(child)
		}
	}
	visit(spec.Root)
	if _, ok := parents[spec.Root]; ok {
		problems = append(problems, "The root can't be another element's child.")
	}
	for key := range spec.Elements {
		if !reached[key] {
			problems = append(problems, fmt.Sprintf("Element %q is not under the root.", key))
		}
	}

	return problems
}

// themeValue is what a theme's strings may hold: color functions, hex, enum
// words and numbers, and nothing that could load or reference anything.
var themeValue = regexp.MustCompile(`^[#A-Za-z0-9 .,%()/+-]{0,64}$`)

// checkTheme rejects theme values the console could not apply safely. The
// console checks the theme's shape itself and drops anything it doesn't know.
func checkTheme(theme any) []string {
	if theme == nil {
		return nil
	}
	fields, ok := theme.(map[string]any)
	if !ok {
		return []string{"The theme must be an object."}
	}
	var problems []string
	if css, ok := fields["css"]; ok {
		problems = checkThemeCSS(css)
		fields = maps.Clone(fields)
		delete(fields, "css")
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				walk(path+"."+k, child)
			}
		case string:
			lower := strings.ToLower(v)
			if !themeValue.MatchString(v) || strings.Contains(lower, "url(") || strings.Contains(lower, "var(") {
				problems = append(problems, fmt.Sprintf("%s: %q is not a color, number or keyword.", path, v))
			}
		case float64, bool:
		default:
			problems = append(problems, fmt.Sprintf("%s must be a string, number or object.", path))
		}
	}
	walk("theme", fields)
	return problems
}

// themeCSSFetches matches CSS that could load a resource from elsewhere, which
// on a public page would tell a third party who is looking, or read the page
// out through attribute selectors. Backslash escapes could spell any of these.
var themeCSSFetches = regexp.MustCompile(`(?i)url\(|image-set\(|image\(|element\(|src\(|@import|@font-face|@namespace|\\|<`)

// checkThemeCSS refuses raw page CSS that could reach outside the page. The
// console scopes the rest to the dashboard itself.
func checkThemeCSS(css any) []string {
	s, ok := css.(string)
	if !ok {
		return []string{"theme.css must be a string."}
	}
	if len(s) > 20_000 {
		return []string{"theme.css holds at most 20000 characters."}
	}
	if m := themeCSSFetches.FindString(themeCSSComments.ReplaceAllString(s, "")); m != "" {
		return []string{fmt.Sprintf("theme.css may not use %q: page CSS can't load anything or use escapes.", m)}
	}
	return nil
}

var themeCSSComments = regexp.MustCompile(`(?s)/\*.*?\*/`)

func (el DashboardElement) childKeys() []string {
	keys := append([]string{}, el.Children...)
	for _, slot := range el.Slots {
		keys = append(keys, slot...)
	}
	return keys
}

// deviceStatePath matches state bindings such as /devices/3/variables/temp.
var deviceStatePath = regexp.MustCompile(`^/devices/(\d+)/variables/([^/]+)$`)

// DashboardReferences finds what the spec reaches on each device, from its
// elements alone: seeded state is the client's and never grants access.
//
//   - Any object with a numeric "device" names that device; a "component"
//     beside it shows and controls that component, so its function takes any
//     argument, a "variable" beside it reads that variable, and an "event"
//     beside it reads the latest event of that name the device published.
//   - A $state path such as /devices/3/variables/temp reads that variable.
//   - An atom.callFunction or atom.setVariable action binding must give the
//     device, the function and its arg, or the variable as literals, and may not sit under
//     "watch", where it would fire for every viewer without a click.
//
// Plugin components and actions get the same checks by following the shape,
// so the server needs no change to support them.
func DashboardReferences(raw map[string]any) (map[int64]*DashboardRefs, []string) {
	refs := map[int64]*DashboardRefs{}
	var problems []string
	get := func(id int64) *DashboardRefs {
		if refs[id] == nil {
			refs[id] = &DashboardRefs{
				Components: map[string]bool{}, Variables: map[string]bool{},
				Functions: map[string]map[string]bool{}, Controlled: map[string]bool{}, Settable: map[string]bool{},
				Events: map[string]bool{},
			}
		}
		return refs[id]
	}

	var walk func(v any, underWatch bool)
	walk = func(v any, underWatch bool) {
		switch v := v.(type) {
		case map[string]any:
			if action, ok := v["action"].(string); ok && strings.HasPrefix(action, "atom.") {
				params, _ := v["params"].(map[string]any)
				id, ok := specDeviceID(params["device"])
				switch {
				case underWatch:
					problems = append(problems, fmt.Sprintf("%s can't run from watch; bind it to an event such as press.", action))
				case !ok:
					problems = append(problems, fmt.Sprintf("%s needs a literal device ID.", action))
				case action == ActionCallFunction:
					name, okName := params["function"].(string)
					arg, okArg := params["arg"].(string)
					if params["arg"] == nil {
						arg, okArg = "", true
					}
					switch {
					case !okName || name == "":
						problems = append(problems, action+" needs a literal function name.")
					case !okArg:
						problems = append(problems, action+" needs a literal arg, or none.")
					default:
						r := get(id)
						if r.Functions[name] == nil {
							r.Functions[name] = map[string]bool{}
						}
						r.Functions[name][arg] = true
					}
				case action == ActionSetVariable:
					if key, ok := params["variable"].(string); ok && key != "" {
						get(id).Settable[key] = true
						get(id).Variables[key] = true
					} else {
						problems = append(problems, action+" needs a literal variable name.")
					}
				}
			}
			if id, ok := specDeviceID(v["device"]); ok {
				r := get(id)
				if s, ok := v["component"].(string); ok && s != "" {
					r.Components[s] = true
				}
				if s, ok := v["variable"].(string); ok && s != "" {
					r.Variables[s] = true
				}
				if s, ok := v["event"].(string); ok && s != "" {
					r.Events[s] = true
				}
			}
			for key, child := range v {
				walk(child, underWatch || key == "watch")
			}
		case []any:
			for _, child := range v {
				walk(child, underWatch)
			}
		case string:
			if m := deviceStatePath.FindStringSubmatch(v); m != nil {
				id, _ := strconv.ParseInt(m[1], 10, 64)
				get(id).Variables[m[2]] = true
			}
		}
	}
	walk(raw["elements"], false)

	return refs, problems
}

func specDeviceID(v any) (int64, bool) {
	switch v := v.(type) {
	case float64:
		if v > 0 && v == float64(int64(v)) {
			return int64(v), true
		}
	case int64:
		return v, v > 0
	case int:
		return int64(v), v > 0
	}
	return 0, false
}

// Expose adds, for each component the spec shows, the function that controls
// it and the variables that hold its state, from the device's own component
// list, so a control can work without naming them in the spec.
func (r *DashboardRefs) Expose(device models.Device) {
	for _, c := range device.Components {
		if !r.Components[c.Name] {
			continue
		}
		if c.Function != "" {
			r.Controlled[c.Function] = true
		}
		for _, key := range c.States {
			r.Variables[key] = true
		}
	}
}

// DashboardTeamEvents finds the events a spec shows from any source, such as
// the CLI or an app: an object with an "event" name and no "device".
func DashboardTeamEvents(raw map[string]any) map[string]bool {
	names := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if name, ok := v["event"].(string); ok && name != "" && v["device"] == nil {
				names[name] = true
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(raw["elements"])
	return names
}

// PublishedDashboard is a public dashboard with the devices it reaches and,
// for each, exactly what it reaches, and the events it shows from any source.
type PublishedDashboard struct {
	Dashboard  models.Dashboard
	Devices    map[int64]models.Device
	Refs       map[int64]*DashboardRefs
	TeamEvents map[string]bool
}

// LoadPublishedDashboard finds the public dashboard at slug. Nobody is signed
// in, so it reads devices by the dashboard's team instead of a caller's.
func LoadPublishedDashboard(ctx context.Context, slug string) (PublishedDashboard, error) {
	dashboard, err := model.Query[models.Dashboard]().WhereEq("slug", slug).WhereEq("public", true).First(ctx)
	if err != nil {
		return PublishedDashboard{}, err
	}
	refs, _ := DashboardReferences(dashboard.Spec.V)
	out := PublishedDashboard{Dashboard: dashboard, Devices: map[int64]models.Device{}, Refs: refs, TeamEvents: DashboardTeamEvents(dashboard.Spec.V)}
	if len(refs) == 0 {
		return out, nil
	}

	devices, err := model.Query[models.Device]().
		WhereEq("team_id", dashboard.TeamID).
		WhereIn("id", slices.Collect(maps.Keys(refs))).
		Get(ctx)
	if err != nil {
		return out, err
	}
	if err := HydrateDevices(ctx, devices); err != nil {
		return out, err
	}
	for _, d := range devices {
		out.Devices[d.ID] = d
		refs[d.ID].Expose(d)
	}

	return out, nil
}

// PublicDevice is the part of a device a published dashboard shows.
type PublicDevice struct {
	ID         int64                    `json:"id"`
	Name       string                   `json:"name"`
	Online     bool                     `json:"online"`
	Components []models.DeviceComponent `json:"components"`
	Variables  map[string]any           `json:"variables"`
}

// PublicEvent is the latest publish of one event a dashboard shows. Device is
// 0 for an event shown from any source.
type PublicEvent struct {
	Device      int64     `json:"device"`
	Name        string    `json:"name"`
	Source      string    `json:"source"`
	Data        string    `json:"data"`
	ContentType string    `json:"content_type"`
	PublishedAt time.Time `json:"published_at"`
}

// PublicEvents finds, for each event the spec shows, the latest time its
// device, or for an event shown from any source anyone, published it.
// Private events stay off public pages.
func (p PublishedDashboard) PublicEvents(ctx context.Context) ([]PublicEvent, error) {
	out := []PublicEvent{}
	latest := func(device int64, name string) error {
		q := model.Query[models.DeviceEvent]().
			WhereEq("team_id", p.Dashboard.TeamID).
			WhereEq("name", name).
			WhereEq("private", false)
		if device != 0 {
			q = q.WhereEq("source_device_id", device)
		}
		ev, err := q.OrderByDesc("published_at").OrderByDesc("id").First(ctx)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		out = append(out, PublicEvent{Device: device, Name: name, Source: ev.SourceName, Data: ev.Data, ContentType: ev.ContentType, PublishedAt: ev.PublishedAt})
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(p.Devices)) {
		for _, name := range slices.Sorted(maps.Keys(p.Refs[id].Events)) {
			if err := latest(id, name); err != nil {
				return nil, err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(p.TeamEvents)) {
		if err := latest(0, name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (p PublishedDashboard) PublicDevices() []PublicDevice {
	out := []PublicDevice{}
	for _, id := range slices.Sorted(maps.Keys(p.Devices)) {
		d, refs := p.Devices[id], p.Refs[id]
		pd := PublicDevice{ID: d.ID, Name: d.Name, Online: d.Online, Components: []models.DeviceComponent{}, Variables: map[string]any{}}
		for _, c := range d.Components {
			if refs.Components[c.Name] {
				pd.Components = append(pd.Components, c)
			}
		}
		for key, value := range d.Variables {
			if refs.Variables[key] {
				pd.Variables[key] = value
			}
		}
		out = append(out, pd)
	}
	return out
}
