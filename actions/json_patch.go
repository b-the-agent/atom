package actions

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// PatchOp is one RFC 6902 JSON Patch operation, as json-render streams them.
type PatchOp struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	From  string `json:"from,omitempty"`
	Value any    `json:"value,omitempty"`
}

// ApplyPatch applies ops to a copy of doc, all or none.
func ApplyPatch(doc map[string]any, ops []PatchOp) (map[string]any, error) {
	var root any = deepCopy(doc)
	for i, op := range ops {
		var err error
		switch op.Op {
		case "add":
			root, err = patchSet(root, op.Path, deepCopy(op.Value), true)
		case "replace":
			root, err = patchSet(root, op.Path, deepCopy(op.Value), false)
		case "remove":
			root, _, err = patchRemove(root, op.Path)
		case "move", "copy":
			var value any
			if value, err = patchGet(root, op.From); err == nil {
				if op.Op == "move" {
					if strings.HasPrefix(op.Path, op.From+"/") {
						err = errors.New("can't move a value into itself")
					} else {
						root, _, err = patchRemove(root, op.From)
					}
				}
				if err == nil {
					root, err = patchSet(root, op.Path, deepCopy(value), true)
				}
			}
		case "test":
			var value any
			if value, err = patchGet(root, op.Path); err == nil && !reflect.DeepEqual(normalize(value), normalize(op.Value)) {
				err = errors.New("test failed")
			}
		default:
			err = fmt.Errorf("unknown op %q", op.Op)
		}
		if err != nil {
			return nil, fmt.Errorf("patch %d (%s %s): %w", i, op.Op, op.Path, err)
		}
	}

	out, ok := root.(map[string]any)
	if !ok {
		return nil, errors.New("the patched spec must be an object")
	}
	return out, nil
}

// arrayIndex matches RFC 6901 array indexes, which have no sign or leading zeros.
var arrayIndex = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

func index(p string) (int, error) {
	if !arrayIndex.MatchString(p) {
		return 0, fmt.Errorf("%q is not an array index", p)
	}
	return strconv.Atoi(p)
}

func pointer(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("path %q must start with /", path)
	}
	parts := strings.Split(path[1:], "/")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
	}
	return parts, nil
}

func patchGet(root any, path string) (any, error) {
	parts, err := pointer(path)
	if err != nil {
		return nil, err
	}
	cur := root
	for _, p := range parts {
		switch c := cur.(type) {
		case map[string]any:
			v, ok := c[p]
			if !ok {
				return nil, fmt.Errorf("%q does not exist", path)
			}
			cur = v
		case []any:
			i, err := index(p)
			if err != nil || i < 0 || i >= len(c) {
				return nil, fmt.Errorf("%q is out of range", path)
			}
			cur = c[i]
		default:
			return nil, fmt.Errorf("%q does not exist", path)
		}
	}
	return cur, nil
}

// patchSet adds or replaces the value at path and returns the new root.
// Arrays are rebuilt, so the parent is written back up the path.
func patchSet(root any, path string, value any, insert bool) (any, error) {
	parts, err := pointer(path)
	if err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return value, nil
	}
	parentPath := "/" + strings.Join(escapeAll(parts[:len(parts)-1]), "/")
	if len(parts) == 1 {
		parentPath = ""
	}
	parent, err := patchGet(root, parentPath)
	if err != nil {
		return nil, err
	}
	last := parts[len(parts)-1]

	switch p := parent.(type) {
	case map[string]any:
		if _, ok := p[last]; !ok && !insert {
			return nil, fmt.Errorf("%q does not exist", path)
		}
		p[last] = value
		return root, nil
	case []any:
		var next []any
		if last == "-" && insert {
			next = append(p, value)
		} else {
			i, err := index(last)
			limit := len(p)
			if !insert {
				limit--
			}
			if err != nil || i < 0 || i > limit {
				return nil, fmt.Errorf("%q is out of range", path)
			}
			if insert {
				next = append(append(append([]any{}, p[:i]...), value), p[i:]...)
			} else {
				next = append([]any{}, p...)
				next[i] = value
			}
		}
		if parentPath == "" {
			return next, nil
		}
		return patchSet(root, parentPath, next, false)
	default:
		return nil, fmt.Errorf("the parent of %q is not an object or array", path)
	}
}

func patchRemove(root any, path string) (any, any, error) {
	parts, err := pointer(path)
	if err != nil || len(parts) == 0 {
		return nil, nil, errors.New("can't remove the whole document")
	}
	parentPath := ""
	if len(parts) > 1 {
		parentPath = "/" + strings.Join(escapeAll(parts[:len(parts)-1]), "/")
	}
	parent, err := patchGet(root, parentPath)
	if err != nil {
		return nil, nil, err
	}
	last := parts[len(parts)-1]

	switch p := parent.(type) {
	case map[string]any:
		v, ok := p[last]
		if !ok {
			return nil, nil, fmt.Errorf("%q does not exist", path)
		}
		delete(p, last)
		return root, v, nil
	case []any:
		i, err := index(last)
		if err != nil || i < 0 || i >= len(p) {
			return nil, nil, fmt.Errorf("%q is out of range", path)
		}
		v := p[i]
		next := append(append([]any{}, p[:i]...), p[i+1:]...)
		if parentPath == "" {
			return next, v, nil
		}
		root, err = patchSet(root, parentPath, next, false)
		return root, v, err
	default:
		return nil, nil, fmt.Errorf("%q does not exist", path)
	}
}

func escapeAll(parts []string) []string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.ReplaceAll(strings.ReplaceAll(p, "~", "~0"), "/", "~1")
	}
	return out
}

func deepCopy(v any) any {
	encoded, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(encoded, &out)
	return out
}

func normalize(v any) any { return deepCopy(v) }
