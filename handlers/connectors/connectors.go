// Package connectors manages the outside services a team stores a
// credential for. The credential goes in and never comes back out.
package connectors

import (
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

var authTypes = []string{
	models.ConnectorAuthBearer, models.ConnectorAuthHeader, models.ConnectorAuthQuery,
	models.ConnectorAuthBasic, models.ConnectorAuthNone,
}

type StoreConnector struct {
	Name     string `json:"name"`
	BaseURL  string `json:"base_url"`
	AuthType string `json:"auth_type"`
	AuthName string `json:"auth_name"`
	Secret   string `json:"secret"`
}

func (f *StoreConnector) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(64), rule.Regex(`^[a-z0-9][a-z0-9-]*$`)),
		rule.Field(&f.BaseURL, rule.Required, rule.Max(2000)),
		rule.Field(&f.AuthType, rule.Required, rule.In(authTypes...)),
		rule.Field(&f.AuthName, rule.Max(100), rule.Regex(`^[A-Za-z0-9_-]*$`)),
		rule.Field(&f.Secret, rule.Max(8000)),
	)
}

type UpdateConnector struct {
	BaseURL  validation.Sometimes[string] `json:"base_url"`
	AuthType validation.Sometimes[string] `json:"auth_type"`
	AuthName validation.Sometimes[string] `json:"auth_name"`
	Secret   validation.Sometimes[string] `json:"secret"`
}

func (f *UpdateConnector) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.BaseURL, rule.Required, rule.Max(2000)),
		rule.Field(&f.AuthType, rule.Required, rule.In(authTypes...)),
		rule.Field(&f.AuthName, rule.Max(100), rule.Regex(`^[A-Za-z0-9_-]*$`)),
		rule.Field(&f.Secret, rule.Max(8000)),
	)
}

func Index(r *web.Request) *web.Response {
	items, err := middleware.Scoped[models.Connector](r).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"connectors": items})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StoreConnector]()
	if err != nil {
		return web.Fail(err)
	}

	var invalid validation.Errors
	if err := actions.CheckConnectorURL(r, form.BaseURL); err != nil {
		invalid.Add("base_url", err.Error())
	}
	if needsName(form.AuthType) && form.AuthName == "" {
		invalid.Add("auth_name", "Name the header or query parameter the secret goes in.")
	}
	exists, err := middleware.Scoped[models.Connector](r).WhereEq("name", form.Name).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if exists {
		invalid.Add("name", "A connector with this name already exists.")
	}
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}

	connector := models.Connector{
		TeamID:     middleware.CallerFrom(r).Team.ID,
		Name:       form.Name,
		BaseURL:    form.BaseURL,
		AuthType:   form.AuthType,
		AuthName:   form.AuthName,
		SecretHint: actions.SecretHint(form.AuthType, form.Secret),
	}
	if form.AuthType != models.ConnectorAuthNone {
		connector.Secret = new(crypt.NewEncrypted(form.Secret))
	}
	if err := model.Create(r, &connector); err != nil {
		return web.Fail(err)
	}

	return web.Created(map[string]any{"connector": connector})
}

func Show(r *web.Request) *web.Response {
	connector, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"connector": connector})
}

func Update(r *web.Request) *web.Response {
	connector, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[UpdateConnector]()
	if err != nil {
		return web.Fail(err)
	}

	var invalid validation.Errors
	if baseURL, ok := form.BaseURL.Get(); ok {
		if err := actions.CheckConnectorURL(r, baseURL); err != nil {
			invalid.Add("base_url", err.Error())
		}
	}
	authType := connector.AuthType
	if v, ok := form.AuthType.Get(); ok {
		authType = v
	}
	authName := connector.AuthName
	if v, ok := form.AuthName.Get(); ok {
		authName = v
	}
	if needsName(authType) && authName == "" {
		invalid.Add("auth_name", "Name the header or query parameter the secret goes in.")
	}
	if len(invalid) > 0 {
		return web.InvalidErrors(invalid)
	}

	updates := db.Values{
		"base_url":  form.BaseURL,
		"auth_type": form.AuthType,
		"auth_name": form.AuthName,
	}
	if secret, ok := form.Secret.Get(); ok {
		updates["secret"] = secret
		updates["secret_hint"] = actions.SecretHint(authType, secret)
	}
	if err := model.Update(r, &connector, updates); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"connector": connector})
}

func Destroy(r *web.Request) *web.Response {
	connector, err := Find(r)
	if err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &connector); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Find loads the caller's connector named by the {connector} route parameter.
func Find(r *web.Request) (models.Connector, error) {
	return middleware.Scoped[models.Connector](r).WhereEq("name", r.PathValue("connector")).First(r)
}

func needsName(authType string) bool {
	return authType == models.ConnectorAuthHeader || authType == models.ConnectorAuthQuery
}
