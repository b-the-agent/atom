// Package operationinvocations runs a connector operation for a device or
// app and returns the shaped result.
package operationinvocations

import (
	"errors"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/actions"
	"app/middleware"
	"app/models"
)

type Invocation struct {
	Args     map[string]any `json:"args"`
	MaxBytes int            `json:"max_bytes"`
}

func Store(r *web.Request) *web.Response {
	input, err := r.Bind[Invocation]()
	if err != nil {
		return web.Fail(err)
	}

	who, err := ConnectorCaller(r)
	if err != nil {
		return web.Fail(err)
	}

	result, err := actions.InvokeOperation(r, who, r.PathValue("operation"), input.Args, input.MaxBytes)
	if err != nil {
		return Refuse(err)
	}

	return web.JSON(result)
}

// ConnectorCaller is the request's caller as connector grants see it,
// including the device a device token acts as.
func ConnectorCaller(r *web.Request) (actions.ConnectorCaller, error) {
	caller := middleware.CallerFrom(r)
	if caller.Token == nil || caller.Token.DeviceID == nil {
		return caller.ConnectorCaller(nil), nil
	}

	device, err := middleware.Scoped[models.Device](r).Find(r, *caller.Token.DeviceID)
	if err != nil {
		return actions.ConnectorCaller{}, err
	}

	return caller.ConnectorCaller(&device), nil
}

// Refuse answers a connector call that never reached the provider.
func Refuse(err error) *web.Response {
	switch {
	case db.IsNotFound(err):
		return web.Abortf(http.StatusNotFound, "No operation or connector has this name.")
	case errors.Is(err, actions.ErrInvokeArgs):
		return web.Abortf(http.StatusUnprocessableEntity, "%s", err.Error())
	case errors.Is(err, actions.ErrConnectorNotGranted):
		return web.Abortf(http.StatusForbidden, "%s", err.Error())
	case errors.Is(err, actions.ErrConnectorRateLimit), errors.Is(err, actions.ErrConnectorBudget):
		return web.Abortf(http.StatusTooManyRequests, "%s", err.Error())
	default:
		return web.Fail(err)
	}
}
