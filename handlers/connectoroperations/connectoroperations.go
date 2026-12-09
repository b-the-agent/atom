// Package connectoroperations manages the named calls a team saves on its
// connectors, which devices invoke by name.
package connectoroperations

import (
	"encoding/json"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
)

var methods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

const namePattern = `^[a-z0-9][a-z0-9._-]*$`

type StoreOperation struct {
	Connector   string            `json:"connector"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Query       map[string]string `json:"query"`
	Body        string            `json:"body"`
	ResultPath  string            `json:"result_path"`
	MaxBytes    int               `json:"max_bytes"`
}

func (f *StoreOperation) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Connector, rule.Required),
		rule.Field(&f.Name, rule.Required, rule.Max(64), rule.Regex(namePattern)),
		rule.Field(&f.Description, rule.Max(500)),
		rule.Field(&f.Method, rule.Required, rule.In(methods...)),
		rule.Field(&f.Path, rule.Required, rule.Max(2000), rule.StartsWith("/")),
		rule.Field(&f.Body, rule.Max(16000)),
		rule.Field(&f.ResultPath, rule.Max(200)),
		rule.Field(&f.MaxBytes, rule.Min(0), rule.Max(16384)),
	)
}

type UpdateOperation struct {
	Description validation.Sometimes[string]            `json:"description"`
	Method      validation.Sometimes[string]            `json:"method"`
	Path        validation.Sometimes[string]            `json:"path"`
	Query       validation.Sometimes[map[string]string] `json:"query"`
	Body        validation.Sometimes[string]            `json:"body"`
	ResultPath  validation.Sometimes[string]            `json:"result_path"`
	MaxBytes    validation.Sometimes[int]               `json:"max_bytes"`
}

func (f *UpdateOperation) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Description, rule.Max(500)),
		rule.Field(&f.Method, rule.Required, rule.In(methods...)),
		rule.Field(&f.Path, rule.Required, rule.Max(2000), rule.StartsWith("/")),
		rule.Field(&f.Body, rule.Max(16000)),
		rule.Field(&f.ResultPath, rule.Max(200)),
		rule.Field(&f.MaxBytes, rule.Min(0), rule.Max(16384)),
	)
}

func Index(r *web.Request) *web.Response {
	items, err := middleware.Scoped[models.ConnectorOperation](r).With("connector").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for i := range items {
		items[i].Hydrate()
	}

	return web.JSON(map[string]any{"operations": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreOperation]()
	if err != nil {
		return web.Fail(err)
	}

	var invalid validation.Errors
	connector, err := middleware.Scoped[models.Connector](r).WhereEq("name", form.Connector).First(r)
	if db.IsNotFound(err) {
		invalid.Add("connector", "No connector has this name.")
	} else if err != nil {
		return web.Fail(err)
	}
	if !jsonBody(form.Body) {
		invalid.Add("body", "The body must be a JSON template.")
	}
	exists, err := middleware.Scoped[models.ConnectorOperation](r).WhereEq("name", form.Name).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if exists {
		invalid.Add("name", "An operation with this name already exists.")
	}
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}

	op := models.ConnectorOperation{
		TeamID:      connector.TeamID,
		ConnectorID: connector.ID,
		Name:        form.Name,
		Description: form.Description,
		Method:      form.Method,
		Path:        form.Path,
		QueryJSON:   encode(form.Query),
		Body:        form.Body,
		ResultPath:  form.ResultPath,
		MaxBytes:    form.MaxBytes,
	}
	if err := model.Create(r, &op); err != nil {
		return web.Fail(err)
	}
	op.Hydrate()
	op.Connector = &connector

	return web.Created(map[string]any{"operation": op})
}

func Show(r *web.Request) *web.Response {
	op, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"operation": op})
}

func Update(r *web.Request) *web.Response {
	op, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateOperation]()
	if err != nil {
		return web.Fail(err)
	}
	if body, ok := form.Body.Get(); ok && !jsonBody(body) {
		var invalid validation.Errors
		invalid.Add("body", "The body must be a JSON template.")
		return web.InvalidErrors(invalid)
	}

	updates := db.Values{
		"description": form.Description,
		"method":      form.Method,
		"path":        form.Path,
		"body":        form.Body,
		"result_path": form.ResultPath,
		"max_bytes":   form.MaxBytes,
	}
	if query, ok := form.Query.Get(); ok {
		updates["query_json"] = encode(query)
	}
	if err := model.Update(r, &op, updates); err != nil {
		return web.Fail(err)
	}
	op.Hydrate()

	return web.JSON(map[string]any{"operation": op})
}

func Destroy(r *web.Request) *web.Response {
	op, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &op); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Find loads the caller's operation named by the {operation} route parameter.
func Find(r *web.Request) (models.ConnectorOperation, error) {
	op, err := middleware.Scoped[models.ConnectorOperation](r).
		WhereEq("name", r.PathValue("operation")).
		With("connector").
		First(r)
	op.Hydrate()

	return op, err
}

func jsonBody(body string) bool {
	return strings.TrimSpace(body) == "" || json.Valid([]byte(body))
}

func encode(query map[string]string) string {
	if query == nil {
		query = map[string]string{}
	}
	b, _ := json.Marshal(query)

	return string(b)
}
