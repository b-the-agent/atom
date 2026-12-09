package publisheddashboardhistory

import (
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/variablehistory"
)

// Index charts a variable a public dashboard reaches, as the API's variable
// history does.
func Index(r *web.Request) *web.Response {
	published, err := actions.LoadPublishedDashboard(r, r.PathValue("slug"))
	if err != nil {
		return web.Fail(err)
	}
	deviceID, _ := strconv.ParseInt(r.PathValue("device"), 10, 64)
	key := r.PathValue("key")
	refs, ok := published.Refs[deviceID]
	if _, known := published.Devices[deviceID]; !ok || !known || !refs.Variables[key] {
		return web.Abort(http.StatusNotFound)
	}

	query := variablehistory.IndexQuery{Hours: 24}
	if err := r.QueryInto(&query); err != nil {
		return web.Fail(err)
	}
	history, err := actions.ReadVariableHistory(r, deviceID, key, time.Duration(query.Hours)*time.Hour, date.Now(r))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(history)
}
