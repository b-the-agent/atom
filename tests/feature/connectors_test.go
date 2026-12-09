package feature_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"app/actions"
	"app/models"
)

// fakeProvider records what Atom sent and answers like a scraping API.
type fakeProvider struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
}

func (p *fakeProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	p.requests = append(p.requests, r)
	p.bodies = append(p.bodies, string(body))
	p.mu.Unlock()

	if r.URL.Path == "/echo" {
		_, _ = w.Write([]byte("you sent " + r.URL.RawQuery))
		return
	}
	if r.URL.Path == "/fail" {
		http.Error(w, `{"error":"quota"}`, http.StatusPaymentRequired)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"data":{"markdown":"# Ünïcode page with a long body that goes on and on","links":[1,2,3]},"echo":` + string(body) + `}`))
}

func (p *fakeProvider) last(t *testing.T) (*http.Request, string) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		t.Fatal("the provider got no request")
	}

	return p.requests[len(p.requests)-1], p.bodies[len(p.bodies)-1]
}

func (r *rig) callAs(token, method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	encoded, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(r.ctx, method, r.srv.URL+"/api/v1"+path, bytes.NewReader(encoded))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)

	return resp.StatusCode, out
}

func (r *rig) mustAPI(method, path string, body any, want int) map[string]any {
	r.t.Helper()
	status, out := r.api(method, path, body)
	if status != want {
		r.t.Fatalf("%s %s: got %d %v, want %d", method, path, status, out, want)
	}

	return out
}

func TestDevicesInvokeConnectorOperationsWithoutSeeingTheSecret(t *testing.T) {
	provider := &fakeProvider{}
	upstream := httptest.NewServer(provider)
	defer upstream.Close()

	r := newRig(t, "CONNECTORS_ALLOW_PRIVATE_EGRESS", "true")
	const secret = "fc-super-secret-key-1234"

	created := r.mustAPI(http.MethodPost, "/connectors", map[string]any{
		"name": "firecrawl", "base_url": upstream.URL + "/v1", "auth_type": "bearer", "secret": secret,
	}, http.StatusCreated)
	if raw, _ := json.Marshal(created); strings.Contains(string(raw), secret) || !strings.Contains(string(raw), "…1234") {
		t.Fatalf("expected only the secret's hint back, got %s", raw)
	}

	r.mustAPI(http.MethodPost, "/operations", map[string]any{
		"connector":   "firecrawl",
		"name":        "web.scrape",
		"method":      "POST",
		"path":        "/scrape/{{site}}",
		"query":       map[string]string{"lang": "{{lang}}"},
		"body":        `{"url":"https://{{site}}/","limit":"{{limit}}","formats":["markdown"]}`,
		"result_path": "data.markdown",
		"max_bytes":   64,
	}, http.StatusCreated)

	kitchen := r.device("kitchen", "home")
	garage := r.device("garage", "shop")
	r.mustAPI(http.MethodPost, "/connector-grants", map[string]any{"connector": "firecrawl", "operation": "web.scrape", "fleet": "home"}, http.StatusCreated)

	args := map[string]any{"site": "example.com/a b", "lang": "en", "limit": 5}

	status, out := r.callAs(kitchen.Token, http.MethodPost, "/operations/web.scrape/invocations", map[string]any{"args": args, "max_bytes": 3})
	if status != http.StatusOK || out["ok"] != true || out["status"] != float64(200) {
		t.Fatalf("expected the kitchen's call to succeed, got %d %v", status, out)
	}
	// 3 bytes ends inside "Ü", which takes two: the cut drops it whole.
	if out["data"] != "# " || out["truncated"] != true {
		t.Fatalf("expected the markdown cut before the split character, got %q truncated=%v", out["data"], out["truncated"])
	}

	req, body := provider.last(t)
	if got := req.Header.Get("Authorization"); got != "Bearer "+secret {
		t.Fatalf("expected the provider to get the secret, got %q", got)
	}
	if req.URL.EscapedPath() != "/v1/scrape/example.com%2Fa%20b" || req.URL.Query().Get("lang") != "en" {
		t.Fatalf("expected the path argument escaped and the query filled, got %s", req.URL.String())
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatal(err)
	}
	if sent["limit"] != float64(5) || sent["url"] != "https://example.com/a b/" {
		t.Fatalf("expected a whole-placeholder argument to keep its JSON type, got %s", body)
	}

	if status, out := r.callAs(garage.Token, http.MethodPost, "/operations/web.scrape/invocations", map[string]any{"args": args}); status != http.StatusForbidden {
		t.Fatalf("expected a device outside the granted fleet to be refused, got %d %v", status, out)
	}
	if status, out := r.callAs(kitchen.Token, http.MethodPost, "/operations/web.scrape/invocations", map[string]any{"args": map[string]any{"site": "x"}}); status != http.StatusUnprocessableEntity {
		t.Fatalf("expected a missing argument to be refused, got %d %v", status, out)
	}

	// The device's own socket reaches the same operation.
	r.connect(&kitchen, map[string]any{})
	r.write(kitchen.Conn, map[string]any{"type": "connector.invoke", "request_id": "r1", "operation": "web.scrape", "args": args})
	result := readFrameOfType(t, r.ctx, kitchen.Conn, "connector.result")
	if result["request_id"] != "r1" || result["ok"] != true || !strings.HasPrefix(result["data"].(string), "# Ünïcode page") {
		t.Fatalf("expected the socket to answer the invocation, got %v", result)
	}

	log := r.mustAPI(http.MethodGet, "/connector-requests?connector=firecrawl", nil, http.StatusOK)
	if raw, _ := json.Marshal(log); len(log["requests"].([]any)) != 2 || strings.Contains(string(raw), secret) {
		t.Fatalf("expected two recorded calls without the secret, got %s", raw)
	}
	listed := r.mustAPI(http.MethodGet, "/connectors", nil, http.StatusOK)
	if raw, _ := json.Marshal(listed); strings.Contains(string(raw), secret) {
		t.Fatalf("expected the connector list to leave out the secret, got %s", raw)
	}
}

func TestConnectorGrantsEnforceLimitsTenancyAndTheProxy(t *testing.T) {
	provider := &fakeProvider{}
	upstream := httptest.NewServer(provider)
	defer upstream.Close()

	r := newRig(t, "CONNECTORS_ALLOW_PRIVATE_EGRESS", "true")
	const secret = "query-secret-9876"

	r.mustAPI(http.MethodPost, "/connectors", map[string]any{
		"name": "weather", "base_url": upstream.URL, "auth_type": "query", "auth_name": "key", "secret": secret,
	}, http.StatusCreated)
	r.mustAPI(http.MethodPost, "/operations", map[string]any{
		"connector": "weather", "name": "weather.now", "method": "GET", "path": "/now",
	}, http.StatusCreated)
	r.mustAPI(http.MethodPost, "/operations", map[string]any{
		"connector": "weather", "name": "weather.fail", "method": "GET", "path": "/fail", "result_path": "data.markdown",
	}, http.StatusCreated)

	desk := r.device("desk", "home")
	r.mustAPI(http.MethodPatch, "/devices/"+strconv.FormatInt(desk.ID, 10), map[string]any{"tags": []string{"sensors"}}, http.StatusOK)
	r.mustAPI(http.MethodPost, "/connector-grants", map[string]any{"connector": "weather", "tag": "sensors", "per_minute": 2}, http.StatusCreated)

	invoke := func(op string) (int, map[string]any) {
		return r.callAs(desk.Token, http.MethodPost, "/operations/"+op+"/invocations", map[string]any{})
	}
	if status, out := invoke("weather.now"); status != http.StatusOK || out["ok"] != true {
		t.Fatalf("expected the tagged device's call to succeed, got %d %v", status, out)
	}
	if req, _ := provider.last(t); req.URL.Query().Get("key") != secret {
		t.Fatalf("expected the secret in the key query parameter, got %s", req.URL.RawQuery)
	}
	status, out := invoke("weather.fail")
	if status != http.StatusOK || out["ok"] != false || out["status"] != float64(402) {
		t.Fatalf("expected the provider's refusal passed through, got %d %v", status, out)
	}
	if data, _ := json.Marshal(out["data"]); !strings.Contains(string(data), "quota") {
		t.Fatalf("expected the provider's error body, not the result path, got %s", data)
	}
	if status, out := invoke("weather.now"); status != http.StatusTooManyRequests {
		t.Fatalf("expected the third call in a minute to hit the grant's limit, got %d %v", status, out)
	}

	// Calls in flight count against the limit, so a burst can't slip past it.
	burst := r.device("burst", "home")
	r.mustAPI(http.MethodPost, "/connector-grants", map[string]any{"connector": "weather", "device": burst.ID, "per_minute": 3}, http.StatusCreated)
	var wg sync.WaitGroup
	var mu sync.Mutex
	statuses := map[int]int{}
	for range 10 {
		wg.Go(func() {
			status, _ := r.callAs(burst.Token, http.MethodPost, "/operations/weather.now/invocations", map[string]any{})
			mu.Lock()
			statuses[status]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if statuses[http.StatusOK] != 3 || statuses[http.StatusTooManyRequests] != 7 {
		t.Fatalf("expected exactly 3 of 10 concurrent calls through, got %v", statuses)
	}

	// An app token reaches the raw proxy only through a grant that allows it.
	app, appToken, err := actions.CreateToken(r.app, r.team.ID, "Home Assistant", models.TokenScopeFleet, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	appID := app.ID
	if status, _ := r.callAs(appToken, http.MethodGet, "/connectors/weather/proxy/now?city=boise", nil); status != http.StatusForbidden {
		t.Fatalf("expected an ungranted app to be refused, got %d", status)
	}
	r.mustAPI(http.MethodPost, "/connector-grants", map[string]any{"connector": "weather", "api_token": appID}, http.StatusCreated)
	if status, _ := r.callAs(appToken, http.MethodGet, "/connectors/weather/proxy/now", nil); status != http.StatusForbidden {
		t.Fatalf("expected a grant without allow_proxy to keep the proxy closed, got %d", status)
	}
	r.mustAPI(http.MethodPost, "/connector-grants", map[string]any{"connector": "weather", "api_token": appID, "allow_proxy": true}, http.StatusCreated)
	status, out = r.callAs(appToken, http.MethodGet, "/connectors/weather/proxy/now?city=boise", nil)
	if status != http.StatusOK || out["data"] == nil {
		t.Fatalf("expected the proxy to pass the provider's answer back, got %d %v", status, out)
	}
	if req, _ := provider.last(t); req.URL.Query().Get("city") != "boise" || req.URL.Query().Get("key") != secret {
		t.Fatalf("expected the caller's query plus the secret, got %s", req.URL.RawQuery)
	}

	if status, _ := r.callAs(appToken, http.MethodGet, "/connectors/weather/proxy/%2e%2e/admin", nil); status != http.StatusUnprocessableEntity {
		t.Fatalf("expected the proxy to refuse a path that climbs out of the base URL, got %d", status)
	}
	echo, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.srv.URL+"/api/v1/connectors/weather/proxy/echo", nil)
	if err != nil {
		t.Fatal(err)
	}
	echo.Header.Set("Authorization", "Bearer "+appToken)
	echoed, err := http.DefaultClient.Do(echo)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(echoed.Body)
	echoed.Body.Close()
	if strings.Contains(string(body), secret) || !strings.Contains(string(body), "[redacted]") {
		t.Fatalf("expected a provider that echoes the secret to have it redacted, got %q", body)
	}
	if echoed.Header.Get("Content-Security-Policy") == "" {
		t.Fatal("expected proxied answers to be sandboxed")
	}

	// Another team sees none of this team's connectors or operations.
	other, _ := newTeam(t, r.app)
	otherAdmin := newToken(t, r.app, other, models.TokenScopeAdmin)
	if status, out := r.callAs(otherAdmin, http.MethodGet, "/connectors", nil); status != http.StatusOK || len(out["connectors"].([]any)) != 0 {
		t.Fatalf("expected another team to see no connectors, got %d %v", status, out)
	}
	if status, _ := r.callAs(otherAdmin, http.MethodPost, "/operations/weather.now/invocations", map[string]any{}); status != http.StatusNotFound {
		t.Fatalf("expected another team's admin to find no operation, got %d", status)
	}
	if status, _ := r.callAs(otherAdmin, http.MethodGet, "/connectors/weather/proxy/now", nil); status != http.StatusNotFound {
		t.Fatalf("expected another team's admin to find no connector, got %d", status)
	}
}

func TestConnectorsRefusePrivateAddresses(t *testing.T) {
	upstream := httptest.NewServer(&fakeProvider{})
	defer upstream.Close()

	r := newRig(t)
	status, out := r.api(http.MethodPost, "/connectors", map[string]any{"name": "local", "base_url": upstream.URL, "auth_type": "none"})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("expected plain http to be refused in production, got %d %v", status, out)
	}

	r.mustAPI(http.MethodPost, "/connectors", map[string]any{"name": "local", "base_url": "https://127.0.0.1:1", "auth_type": "none"}, http.StatusCreated)
	r.mustAPI(http.MethodPost, "/operations", map[string]any{"connector": "local", "name": "local.get", "method": "GET", "path": "/"}, http.StatusCreated)
	status, out = r.api(http.MethodPost, "/operations/local.get/invocations", map[string]any{})
	if status != http.StatusOK || out["ok"] != false || !strings.Contains(out["error"].(string), "private address") {
		t.Fatalf("expected the call to a loopback address to be refused, got %d %v", status, out)
	}
}
