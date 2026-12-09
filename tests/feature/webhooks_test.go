package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
)

// receiver is a webhook endpoint that checks signatures the way b does.
type receiver struct {
	mu     sync.Mutex
	secret string
	fail   bool
	got    []map[string]any
	ids    []string
}

func (rc *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	t, v1, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Atom-Signature"), "t="), ",v1=")
	mac := hmac.New(sha256.New, []byte(rc.secret))
	mac.Write([]byte(t + "." + string(body)))
	if !hmac.Equal([]byte(v1), []byte(hex.EncodeToString(mac.Sum(nil)))) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)

	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.ids = append(rc.ids, r.Header.Get("Atom-Event-Id"))
	if rc.fail {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	rc.got = append(rc.got, payload)
}

func (rc *receiver) received() ([]map[string]any, []string) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]map[string]any(nil), rc.got...), append([]string(nil), rc.ids...)
}

func TestWebhooksDeliverSignedNoticesTheEndpointAskedFor(t *testing.T) {
	rc := &receiver{secret: "whsec_0123456789abcdef"}
	endpoint := httptest.NewServer(rc)
	defer endpoint.Close()
	r := newRig(t, "CONNECTORS_ALLOW_PRIVATE_EGRESS", "true")
	r.mustAPI(http.MethodPost, "/fleets", map[string]any{"name": "home"}, http.StatusCreated)
	porch := r.device("porch", "home")
	deliver := func() {
		t.Helper()
		// Retries and held-back notices come due as if their time had passed.
		if _, err := model.Query[models.WebhookDelivery]().WhereNull("delivered_at").WhereNull("failed_at").
			Update(r.app, db.Values{"next_attempt_at": time.Now().Add(-time.Second)}); err != nil {
			t.Fatal(err)
		}
		if err := actions.DeliverWebhooks(r.app); err != nil {
			t.Fatal(err)
		}
	}

	created := r.mustAPI(http.MethodPost, "/webhooks", map[string]any{
		"url": endpoint.URL, "secret": rc.secret, "types": []string{"device.event", "device.offline"}, "prefixes": []string{"motion/"},
	}, http.StatusCreated)
	hook := created["webhook"].(map[string]any)
	if _, leaked := hook["secret"]; leaked || strings.Contains(mustMarshal(created), rc.secret) {
		t.Fatalf("the secret came back: %v", created)
	}
	path := "/webhooks/" + strconv.FormatInt(int64(hook["id"].(float64)), 10)

	// Another team's endpoint hears nothing of this team.
	other, _ := newTeam(t, r.app)
	otherHook := models.Webhook{TeamID: other.ID, URL: endpoint.URL, TypesJSON: "[]", PrefixesJSON: `[""]`, DeviceIDsJSON: "[]", FleetsJSON: "[]", Enabled: true}
	otherHook.Secret.Value = "someone-elses-secret"
	if err := model.Create(r.app, &otherHook); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"motion/front", "temperature"} {
		r.mustAPI(http.MethodPost, "/events", map[string]any{"name": name, "data": "1"}, http.StatusCreated)
	}
	device, err := model.Find[models.Device](r.app, porch.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A device that drops and comes straight back is a blip, not news...
	actions.NotifyPresence(r.app, device, false, "")
	actions.NotifyPresence(r.app, device, true, "")
	deliver()

	got, _ := rc.received()
	if len(got) != 1 || got[0]["type"] != "device.event" || got[0]["data"].(map[string]any)["name"] != "motion/front" {
		t.Fatalf("expected only the motion event, got %v", got)
	}
	if team := got[0]["team"].(map[string]any); team["id"] != strconv.FormatInt(r.team.ID, 10) || team["slug"] != r.team.Slug {
		t.Fatalf("expected the team, got %v", team)
	}

	// ...but one that stays gone is, with why it left.
	actions.NotifyPresence(r.app, device, false, "sleep")
	deliver()
	got, _ = rc.received()
	offline := got[len(got)-1]
	if offline["type"] != "device.offline" || offline["data"].(map[string]any)["reason"] != "sleep" ||
		offline["subject"].(map[string]any)["id"] != strconv.FormatInt(porch.ID, 10) {
		t.Fatalf("expected porch offline asleep, got %v", offline)
	}

	// A failed delivery comes back later with the same event ID.
	rc.mu.Lock()
	rc.fail = true
	rc.mu.Unlock()
	r.mustAPI(http.MethodPost, "/events", map[string]any{"name": "motion/back", "data": "1"}, http.StatusCreated)
	deliver()
	rc.mu.Lock()
	rc.fail = false
	rc.mu.Unlock()
	deliver()
	got, ids := rc.received()
	if last := got[len(got)-1]; last["data"].(map[string]any)["name"] != "motion/back" || ids[len(ids)-1] != ids[len(ids)-2] || last["id"] != ids[len(ids)-1] {
		t.Fatalf("expected the retry to resend the same event, got ids %v", ids)
	}
	deliveries := r.mustAPI(http.MethodGet, path+"/deliveries", nil, http.StatusOK)["deliveries"].([]any)
	if latest := deliveries[0].(map[string]any); latest["attempts"] != float64(2) || latest["delivered_at"] == nil {
		t.Fatalf("expected the retried delivery recorded, got %v", latest)
	}

	// Narrowing to a fleet the device isn't in stops its events.
	r.mustAPI(http.MethodPost, "/fleets", map[string]any{"name": "shop"}, http.StatusCreated)
	r.mustAPI(http.MethodPatch, path, map[string]any{"fleets": []string{"shop"}}, http.StatusOK)
	before := len(got)
	r.mustAPI(http.MethodPost, "/events", map[string]any{"name": "motion/side", "data": "1", "fleet": "home"}, http.StatusCreated)
	deliver()
	if got, _ = rc.received(); len(got) != before {
		t.Fatalf("expected nothing for another fleet, got %v", got[before:])
	}

	if n, err := model.Query[models.WebhookDelivery]().WhereEq("webhook_id", otherHook.ID).Count(r.app); err != nil || n != 0 {
		t.Fatalf("expected nothing queued for another team, got %d (%v)", n, err)
	}

	test := r.mustAPI(http.MethodPost, path+"/tests", nil, http.StatusCreated)["delivery"].(map[string]any)
	if test["type"] != "webhook.test" || test["last_status"] != float64(200) {
		t.Fatalf("expected the test delivered, got %v", test)
	}
}

func mustMarshal(v any) string {
	encoded, _ := json.Marshal(v)
	return string(encoded)
}
