// Package connectorproxies forwards a raw request to a connector's service,
// adding the connector's secret, for callers whose grant allows the proxy.
package connectorproxies

import (
	"cmp"
	"errors"
	"io"
	"net/http"

	"go.laravel.com/web"

	"app/actions"
	"app/handlers/connectors"
	"app/handlers/operationinvocations"
	"app/middleware"
)

const maxProxyBody = 1 << 20

func Handle(r *web.Request) *web.Response {
	// A browser sends its session cookie on a cross-site link, so only tokens reach the proxy.
	if middleware.CallerFrom(r).Token == nil {
		return web.Abortf(http.StatusForbidden, "The proxy takes bearer tokens only.")
	}

	connector, err := connectors.Find(r)
	if err != nil {
		return operationinvocations.Refuse(err)
	}

	who, err := operationinvocations.ConnectorCaller(r)
	if err != nil {
		return web.Fail(err)
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxProxyBody+1))
	if err != nil {
		return web.Fail(err)
	}
	if len(body) > maxProxyBody {
		return web.Abortf(http.StatusRequestEntityTooLarge, "Proxied requests are at most %d bytes.", maxProxyBody)
	}

	query := r.URL.Query()
	query.Del("token")
	res, err := actions.ProxyConnector(r, who, connector, r.Method, r.PathValue("path"), query, body, r.Header.Get("Content-Type"))
	if errors.Is(err, actions.ErrInvokeArgs) || errors.Is(err, actions.ErrConnectorNotGranted) || errors.Is(err, actions.ErrConnectorRateLimit) || errors.Is(err, actions.ErrConnectorBudget) {
		return operationinvocations.Refuse(err)
	}
	if err != nil {
		return web.Abortf(http.StatusBadGateway, "%s", err.Error())
	}

	// The provider's answer is served from Atom's origin, so a page in it must not run as Atom.
	return web.Text(string(res.Body)).
		WithHeader("Content-Type", cmp.Or(res.ContentType, "application/octet-stream")).
		WithHeader("Content-Security-Policy", "sandbox; default-src 'none'").
		WithHeader("Content-Disposition", "attachment").
		WithStatus(res.Status)
}
