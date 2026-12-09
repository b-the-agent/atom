package uipreview

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The catalog agents read and the firmware's renderer are written separately, so every type
// the catalog offers must draw without the renderer calling it unknown.
func TestCatalogTypesRender(t *testing.T) {
	elements := map[string]any{}
	var children []string
	for _, el := range Catalog {
		key := "e_" + el.Type
		children = append(children, key)
		elements[key] = map[string]any{"type": el.Type, "props": map[string]any{}}
	}
	elements["root"] = map[string]any{"type": "column", "children": children}
	spec, _ := json.Marshal(map[string]any{"root": "root", "elements": elements})

	if errs, _ := CheckSpec(spec); len(errs) > 0 {
		t.Fatalf("CheckSpec: %v", errs)
	}
	res, err := Render(context.Background(), spec, Display{ID: "main", Width: 320, Height: 1024, Depth: 16, Touch: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "unknown type") {
			t.Error(w)
		}
	}
	for _, key := range children {
		if _, ok := res.Boxes[key]; !ok {
			t.Errorf("%s was not laid out", key)
		}
	}
}
