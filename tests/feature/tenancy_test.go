package feature_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
	"app/tests"
)

// fleet is one team's device, release, deployment, and tokens.
type fleet struct {
	team       models.Team
	owner      models.User
	adminToken string
	device     models.Device
	deviceTok  string
	release    models.FirmwareRelease
	deployment models.OTADeployment
}

func newFleet(t *testing.T, client *laraveltest.Client) fleet {
	t.Helper()

	ctx := client.Context()
	team, owner := newTeam(t, ctx)
	f := fleet{team: team, owner: owner, adminToken: newToken(t, ctx, team, models.TokenScopeAdmin)}

	created := client.WithToken(f.adminToken).PostJSON("/api/v1/devices", map[string]any{
		"name": "sensor",
	}).AssertCreated().JSON[deviceCreateResp]()
	f.device, f.deviceTok = created.Device, created.Token

	f.release = models.FirmwareRelease{
		TeamID: team.ID, UID: "rel_" + team.Slug, Version: "1.0.0", Filename: "fw.bin",
		StoragePath: "firmware/missing.bin", SHA256: "abc", SizeBytes: 3,
	}
	if err := model.Create(ctx, &f.release); err != nil {
		t.Fatal(err)
	}

	deployment, _, err := actions.CreateOTADeployment(ctx, f.device, f.release, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.deployment = deployment

	return f
}

func TestTeamsCannotReachEachOthersFleet(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	a := newFleet(t, client)
	b := newFleet(t, client)

	client.WithToken(a.adminToken).PostJSON("/api/v1/events", map[string]any{"name": "temp", "data": "21"}).AssertCreated()

	asB := client.WithToken(b.adminToken)
	device := fmt.Sprintf("/api/v1/devices/%d", a.device.ID)
	release := fmt.Sprintf("/api/v1/releases/%d", a.release.ID)

	asB.GetJSON("/api/v1/devices").AssertOK().AssertJSONCount("devices", 1).AssertJSONPath("devices.0.id", b.device.ID)
	asB.GetJSON("/api/v1/releases").AssertOK().AssertJSONCount("releases", 1).AssertJSONPath("releases.0.id", b.release.ID)
	asB.GetJSON("/api/v1/ota").AssertOK().AssertJSONCount("deployments", 1).AssertJSONPath("deployments.0.id", b.deployment.ID)
	asB.GetJSON("/api/v1/events?prefix=temp").AssertOK().AssertJSONCount("events", 0)
	asB.GetJSON(fmt.Sprintf("/api/v1/events?device_id=%d", a.device.ID)).AssertOK().AssertJSONCount("events", 0)
	asB.GetJSON("/api/v1/tokens").AssertOK().AssertJSONCount("tokens", 2)

	asB.GetJSON(device).AssertNotFound()
	asB.PatchJSON(device, map[string]any{"name": "hijacked"}).AssertNotFound()
	asB.DeleteJSON(device).AssertNotFound()
	asB.GetJSON(device + "/variables").AssertNotFound()
	asB.PutJSON(device+"/variables/temp", map[string]any{"value": 1}).AssertNotFound()
	asB.PostJSON(device+"/functions/reboot", map[string]any{}).AssertNotFound()
	asB.GetJSON(device + "/ota").AssertNotFound()
	asB.PostJSON(device+"/ota", map[string]any{"release_id": b.release.ID}).AssertNotFound()

	asB.GetJSON(release).AssertNotFound()
	asB.GetJSON(release + "/binary").AssertNotFound()
	asB.DeleteJSON(release).AssertNotFound()
	asB.PostJSON(fmt.Sprintf("/api/v1/devices/%d/ota", b.device.ID), map[string]any{"release_id": a.release.ID}).AssertNotFound()

	// Both teams' devices sit in a fleet named "default"; a rollout stays in the caller's.
	asB.PostJSON("/api/v1/fleets/default/ota", map[string]any{"release_id": b.release.ID}).
		AssertCreated().
		AssertJSONCount("deployments", 1).
		AssertJSONPath("deployments.0.device_id", b.device.ID)
	asB.PostJSON("/api/v1/fleets/default/ota", map[string]any{"release_id": a.release.ID}).AssertNotFound()

	asB.PostJSON("/api/v1/tokens", map[string]any{"name": "spy", "scope": "device", "device_id": a.device.ID}).
		AssertInvalid("device_id")

	aToken, err := model.Query[models.APIToken]().WhereEq("team_id", a.team.ID).WhereNull("device_id").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	asB.DeleteJSON(fmt.Sprintf("/api/v1/tokens/%d", aToken.ID)).AssertNotFound()

	client.AssertDatabaseHas("devices", db.Values{"id": a.device.ID, "name": "sensor"})
	client.AssertDatabaseCount("ota_deployments", 3)
}

func TestTokenScopesLimitWhatACallerCanDo(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	f := newFleet(t, client)
	device := fmt.Sprintf("/api/v1/devices/%d", f.device.ID)

	asDevice := client.WithToken(f.deviceTok)
	asDevice.GetJSON("/api/v1/devices").AssertForbidden()
	asDevice.DeleteJSON(device).AssertForbidden()
	asDevice.PostJSON(device+"/ota", map[string]any{"release_id": f.release.ID}).AssertForbidden()
	asDevice.GetJSON("/api/v1/tokens").AssertForbidden()
	asDevice.PostJSON("/api/v1/events", map[string]any{"name": "boot"}).
		AssertCreated().
		AssertJSONPath("event.source_device_id", f.device.ID)
	asDevice.GetJSON("/api/v1/events").AssertOK()

	asFleet := client.WithToken(newToken(t, ctx, f.team, models.TokenScopeFleet))
	asFleet.GetJSON("/api/v1/devices").AssertOK()
	asFleet.PostJSON("/api/v1/tokens", map[string]any{"name": "more"}).AssertForbidden()

	asAdmin := client.WithToken(f.adminToken)
	asAdmin.PostJSON("/api/v1/tokens", map[string]any{"name": "loose", "scope": "device"}).AssertInvalid("device_id")
	asAdmin.PostJSON("/api/v1/tokens", map[string]any{"name": "odd", "scope": "admin", "device_id": f.device.ID}).
		AssertInvalid("device_id")
}

func TestTheDashboardCallsTheAPIWithItsSession(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	a := newFleet(t, client)
	b := newFleet(t, client)
	member := newMember(t, ctx, a.team, models.RoleMember)

	client.GetJSON("/api/v1/devices").AssertUnauthorized()

	asOwner := client.ActingAs(&a.owner)
	asOwner.GetJSON("/api/v1/devices").AssertOK().AssertJSONCount("devices", 1).AssertJSONPath("devices.0.id", a.device.ID)
	asOwner.GetJSON(fmt.Sprintf("/api/v1/devices/%d", b.device.ID)).AssertNotFound()
	asOwner.PostJSON("/api/v1/tokens", map[string]any{"name": "cli"}).AssertCreated().AssertJSONPath("token.team_id", a.team.ID)
	asOwner.PostJSON("/api/v1/events", map[string]any{"name": "note"}).
		AssertCreated().
		AssertJSONPath("event.source_name", a.owner.Name)

	asMember := client.ActingAs(&member)
	asMember.PostJSON("/api/v1/devices", map[string]any{"name": "added-by-member"}).AssertCreated()
	asMember.GetJSON("/api/v1/tokens").AssertForbidden()

	// A page rendered for another team is stale once the user switches teams.
	asOwner.WithHeader("X-Team-ID", fmt.Sprint(a.team.ID)).GetJSON("/api/v1/devices").AssertOK()
	asOwner.WithHeader("X-Team-ID", fmt.Sprint(b.team.ID)).GetJSON("/api/v1/devices").AssertConflict()
}

func TestSessionRequestsFromOtherSitesAreRejected(t *testing.T) {
	client := tests.New(t)
	_, owner := newTeam(t, client.Context())

	client.Post("/login", url.Values{"email": {owner.Email}, "password": {"password"}}).AssertRedirect("/")

	client.WithHeader("Sec-Fetch-Site", "cross-site").
		PostJSON("/api/v1/devices", map[string]any{"name": "forged"}).
		AssertStatus(419)
	client.AssertDatabaseMissing("devices", db.Values{"name": "forged"})

	client.PostJSON("/api/v1/devices", map[string]any{"name": "real"}).AssertCreated()
}

func TestLiveStreamsStayInsideTheTeam(t *testing.T) {
	app, srv := startLiveTestServer(t)
	ctx := app.Context(context.Background())
	teamA, _ := newTeam(t, ctx)
	teamB, _ := newTeam(t, ctx)

	reqCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream := srv.URL + "/api/v1/events/stream?token=" + newToken(t, ctx, teamB, models.TokenScopeAdmin)
	req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, stream, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = actions.PublishEvent(ctx, actions.PublishEventInput{TeamID: teamA.ID, Name: "secret", Data: "a"})
		_, _ = actions.PublishEvent(ctx, actions.PublishEventInput{TeamID: teamB.ID, Name: "ours", Data: "b"})
	}()

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data: ")
		if !ok {
			continue
		}

		var got models.DeviceEvent
		if err := json.Unmarshal([]byte(data), &got); err != nil {
			t.Fatal(err)
		}
		if got.Name != "ours" {
			t.Fatalf("team B's stream delivered %q from team %d", got.Name, got.TeamID)
		}

		return
	}

	t.Fatalf("stream ended without team B's event: %v", scanner.Err())
}

// liveBrowser signs user in to a live server and returns a client holding the
// session cookie, plus a dialer that opens the socket with it.
func liveBrowser(t *testing.T, srv *httptest.Server, user models.User) (*http.Client, func(ctx context.Context, origin string) (*websocket.Conn, *http.Response, error)) {
	t.Helper()

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	post(t, browser, srv.URL+"/login", url.Values{"email": {user.Email}, "password": {"password"}})

	server, _ := url.Parse(srv.URL)
	dial := func(ctx context.Context, origin string) (*websocket.Conn, *http.Response, error) {
		header := http.Header{"Origin": {origin}}
		for _, cookie := range jar.Cookies(server) {
			header.Add("Cookie", cookie.String())
		}

		return websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws", &websocket.DialOptions{HTTPHeader: header})
	}

	return browser, dial
}

func post(t *testing.T, browser *http.Client, target string, form url.Values) {
	t.Helper()

	req, _ := http.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

func TestTheSocketAcceptsASessionOnlyFromTheDashboardsOrigin(t *testing.T) {
	app, srv := startLiveTestServer(t)
	_, owner := newTeam(t, app.Context(context.Background()))
	_, dial := liveBrowser(t, srv, owner)

	dialCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, resp, err := dial(dialCtx, "https://evil.example"); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected a foreign origin to be refused with 403, got %v, %v", resp, err)
	}

	conn, _, err := dial(dialCtx, srv.URL)
	if err != nil {
		t.Fatalf("expected the dashboard's own origin to connect: %v", err)
	}
	defer conn.CloseNow()

	if frame := readFrameOfType(t, dialCtx, conn, "connected"); frame["client_id"] == "" {
		t.Fatalf("unexpected connected frame: %+v", frame)
	}
}

func TestSigningOutClosesTheSessionsOpenSocket(t *testing.T) {
	t.Setenv("STREAM_RECHECK_INTERVAL", "50ms")
	app, srv := startLiveTestServer(t)
	_, owner := newTeam(t, app.Context(context.Background()))
	browser, dial := liveBrowser(t, srv, owner)

	dialCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := dial(dialCtx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readFrameOfType(t, dialCtx, conn, "connected")

	post(t, browser, srv.URL+"/logout", nil)

	if _, _, err := conn.Read(dialCtx); err == nil || dialCtx.Err() != nil {
		t.Fatalf("expected the server to close the socket after signing out, got %v", err)
	}
}

func TestARevokedTokenLosesItsOpenSocket(t *testing.T) {
	t.Setenv("STREAM_RECHECK_INTERVAL", "50ms")
	app, srv := startLiveTestServer(t)
	ctx := app.Context(context.Background())
	team, _ := newTeam(t, ctx)
	token := newToken(t, ctx, team, models.TokenScopeAdmin)

	dialCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(dialCtx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws?token="+token, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readFrameOfType(t, dialCtx, conn, "connected")

	if _, err := db.Table("api_tokens").WhereEq("team_id", team.ID).Delete(ctx); err != nil {
		t.Fatal(err)
	}

	if _, _, err := conn.Read(dialCtx); err == nil || dialCtx.Err() != nil {
		t.Fatalf("expected the server to close the socket after the token was revoked, got %v", err)
	}
}

func TestADeviceSocketDoesNotWatchItsTeammates(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())
	team, _ := newTeam(t, appCtx)
	adminToken := newToken(t, appCtx, team, models.TokenScopeAdmin)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	connect := func(token string) *websocket.Conn {
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws?token="+token, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		readFrameOfType(t, ctx, conn, "connected")

		return conn
	}
	deviceToken := func(name string) (models.Device, string) {
		device := models.Device{
			TeamID: team.ID, UID: "dev_" + name, Name: name, Fleet: "default", Platform: "generic",
			FirmwareVersion: "1.0.0", FunctionsJSON: "[]", MetadataJSON: "{}",
		}
		if err := model.Create(appCtx, &device); err != nil {
			t.Fatal(err)
		}
		_, token, err := actions.CreateToken(appCtx, team.ID, name, models.TokenScopeDevice, &device.ID, nil)
		if err != nil {
			t.Fatal(err)
		}

		return device, token
	}

	_, watcherToken := deviceToken("watcher")
	neighbour, neighbourToken := deviceToken("neighbour")

	watcher := connect(watcherToken)
	dashboard := connect(adminToken)
	connect(neighbourToken)

	for readFrameOfType(t, ctx, dashboard, "presence")["uid"] != neighbour.UID {
	}

	quiet, stop := context.WithTimeout(ctx, 300*time.Millisecond)
	defer stop()
	for {
		var frame wsFrame
		if err := wsjson.Read(quiet, watcher, &frame); err != nil {
			return
		}
		if frame["type"] == "presence" && frame["uid"] == neighbour.UID {
			t.Fatalf("a device socket saw another device's presence: %+v", frame)
		}
	}
}

func TestDeviceUpdatesStayInsideTheTeam(t *testing.T) {
	app, srv := startLiveTestServer(t)
	appCtx := app.Context(context.Background())
	teamA, _ := newTeam(t, appCtx)
	teamB, _ := newTeam(t, appCtx)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	connect := func(token string) *websocket.Conn {
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/ws?token="+token, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		readFrameOfType(t, ctx, conn, "connected")

		return conn
	}
	device := func(team models.Team, name string) (models.Device, *websocket.Conn) {
		d := models.Device{
			TeamID: team.ID, UID: "dev_" + name, Name: name, Fleet: "default", Platform: "generic",
			FirmwareVersion: "1.0.0", FunctionsJSON: "[]", MetadataJSON: "{}",
		}
		if err := model.Create(appCtx, &d); err != nil {
			t.Fatal(err)
		}
		_, token, err := actions.CreateToken(appCtx, team.ID, name, models.TokenScopeDevice, &d.ID, nil)
		if err != nil {
			t.Fatal(err)
		}

		return d, connect(token)
	}

	dashboardB := connect(newToken(t, appCtx, teamB, models.TokenScopeAdmin))
	_, connA := device(teamA, "theirs")
	ours, connB := device(teamB, "ours")

	hello := map[string]any{
		"type":       "device.hello",
		"variables":  map[string]any{"lamp": true},
		"components": []map[string]any{{"name": "lamp", "type": "switch", "states": map[string]any{"power": "lamp"}}},
	}
	if err := wsjson.Write(ctx, connA, hello); err != nil {
		t.Fatal(err)
	}
	if err := wsjson.Write(ctx, connA, map[string]any{"type": "variable.set", "key": "lamp", "value": false}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := wsjson.Write(ctx, connB, hello); err != nil {
		t.Fatal(err)
	}

	if got := readFrameOfType(t, ctx, dashboardB, "device.update"); got["device_id"] != float64(ours.ID) {
		t.Fatalf("team B's dashboard got another team's device update: %+v", got)
	}
}
