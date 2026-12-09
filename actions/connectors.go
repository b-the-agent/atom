package actions

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/tracing"
	"go.opentelemetry.io/otel/codes"

	"app/models"
	"app/services"
)

const (
	// DefaultInvokeBytes is how much of a result a caller gets when it doesn't
	// say; a microcontroller has little room for more.
	DefaultInvokeBytes = 1024
	// MaxInvokeBytes keeps a result inside one device frame.
	MaxInvokeBytes = MaxEventData
	// MaxInvokeArgs bounds the arguments of one invocation, as JSON.
	MaxInvokeArgs = 4096

	// maxConnectorResponse is the most of a provider's answer Atom reads.
	maxConnectorResponse  = 4 << 20
	defaultGrantPerMinute = 60
	// Records outlive a calendar month, since monthly limits count them.
	connectorRequestRetention = 35 * 24 * time.Hour
)

var (
	ErrConnectorURL        = errors.New("use an https URL without a user, password, query, or fragment")
	ErrConnectorNotGranted = errors.New("no connector grant lets this caller make this call")
	ErrConnectorRateLimit  = errors.New("connector grant is over its per-minute limit")
	ErrConnectorBudget     = errors.New("connector grant has used its monthly calls")
	ErrInvokeArgs          = errors.New("invalid arguments")
)

// ConnectorCaller is who makes a connector call: a device, or an API token
// such as an app's. Unrestricted callers (team admins) need no grant.
type ConnectorCaller struct {
	TeamID       int64
	Name         string
	Device       *models.Device
	TokenID      *int64
	Unrestricted bool
}

// InvokeResult is what a caller gets back from an operation. Data is the
// result after the operation's result_path, as JSON when it fits in the
// caller's byte limit, and otherwise as text cut to that limit.
type InvokeResult struct {
	OK        bool   `json:"ok"`
	Status    int    `json:"status"`
	Data      any    `json:"data"`
	Truncated bool   `json:"truncated"`
	Error     string `json:"error,omitempty"`
}

// CheckConnectorURL accepts a connector's base URL. Plain http is only for
// tests and local development, which also allow private addresses.
func CheckConnectorURL(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ErrConnectorURL
	}
	if u.Scheme == "https" || (u.Scheme == "http" && services.From(ctx).EgressAllowsPrivate) {
		return nil
	}

	return ErrConnectorURL
}

// SecretHint shows enough of a secret to tell two apart: the end of a key,
// or the user of a basic-auth pair.
func SecretHint(authType, secret string) string {
	if authType == models.ConnectorAuthBasic {
		user, _, _ := strings.Cut(secret, ":")
		return user + ":" + strings.Repeat("•", 4)
	}
	if len(secret) <= 8 {
		return strings.Repeat("•", 4)
	}

	return "…" + secret[len(secret)-4:]
}

// InvokeOperation runs the team's operation named name for who, filling its
// templates from args.
func InvokeOperation(ctx context.Context, who ConnectorCaller, name string, args map[string]any, maxBytes int) (InvokeResult, error) {
	op, err := model.Query[models.ConnectorOperation]().
		WhereEq("team_id", who.TeamID).
		WhereEq("name", name).
		With("connector").
		First(ctx)
	if err != nil {
		return InvokeResult{}, err
	}
	op.Hydrate()

	if encoded, _ := json.Marshal(args); len(encoded) > MaxInvokeArgs {
		return InvokeResult{}, fmt.Errorf("%w: arguments are larger than %d bytes", ErrInvokeArgs, MaxInvokeArgs)
	}

	path, err := fillTemplate(op.Path, args, url.PathEscape)
	if err != nil {
		return InvokeResult{}, err
	}
	if climbs(path) {
		return InvokeResult{}, fmt.Errorf("%w: path arguments can't be . or ..", ErrInvokeArgs)
	}
	query := url.Values{}
	for key, value := range op.Query {
		filled, err := fillTemplate(value, args, nil)
		if err != nil {
			return InvokeResult{}, err
		}
		query.Set(key, filled)
	}
	var body []byte
	if strings.TrimSpace(op.Body) != "" {
		var tpl any
		if err := json.Unmarshal([]byte(op.Body), &tpl); err != nil {
			return InvokeResult{}, fmt.Errorf("operation %s has a body that is not JSON: %w", op.Name, err)
		}
		filled, err := fillJSON(tpl, args)
		if err != nil {
			return InvokeResult{}, err
		}
		body, _ = json.Marshal(filled)
	}

	limit := clampInvokeBytes(maxBytes, op.MaxBytes)
	call := connectorCall{
		connector: *op.Connector,
		operation: &op,
		who:       who,
		method:    op.Method,
		path:      path,
		query:     query,
		body:      body,
	}
	if body != nil {
		call.contentType = "application/json"
	}
	if err := call.reserve(ctx, false); err != nil {
		return InvokeResult{}, err
	}
	res, err := call.do(ctx)
	if err != nil {
		return InvokeResult{OK: false, Error: err.Error()}, nil
	}

	result := InvokeResult{OK: res.status >= 200 && res.status < 300, Status: res.status}
	data, truncated, shapeErr := shapeResult(res.body, res.contentType, op.ResultPath, limit, result.OK)
	result.Data, result.Truncated = data, truncated
	if shapeErr != nil {
		result.OK = false
		result.Error = shapeErr.Error()
	} else if !result.OK {
		result.Error = fmt.Sprintf("%s answered %d", op.Connector.Name, res.status)
	}

	return result, nil
}

// ProxyResponse is a provider's answer passed back through the proxy.
type ProxyResponse struct {
	Status      int
	ContentType string
	Body        []byte
}

// ProxyConnector forwards a raw request to connector, adding its secret. Only
// grants that allow the proxy, or an unrestricted caller, may use it.
func ProxyConnector(ctx context.Context, who ConnectorCaller, connector models.Connector, method, path string, query url.Values, body []byte, contentType string) (ProxyResponse, error) {
	escaped, err := proxyPath(path)
	if err != nil {
		return ProxyResponse{}, err
	}

	call := connectorCall{
		connector:   connector,
		who:         who,
		method:      method,
		path:        escaped,
		query:       query,
		body:        body,
		contentType: contentType,
	}
	if err := call.reserve(ctx, true); err != nil {
		return ProxyResponse{}, err
	}
	res, err := call.do(ctx)
	if err != nil {
		return ProxyResponse{}, err
	}

	return ProxyResponse{Status: res.status, ContentType: res.contentType, Body: res.body}, nil
}

// proxyPath escapes the proxy's {path...}, which arrives unescaped, one
// segment at a time, refusing . and .. so it can't leave the base URL's path.
func proxyPath(raw string) (string, error) {
	segments := strings.Split(strings.TrimPrefix(raw, "/"), "/")
	for i, segment := range segments {
		if segment == "." || segment == ".." {
			return "", fmt.Errorf("%w: the path can't contain . or .. segments", ErrInvokeArgs)
		}
		segments[i] = url.PathEscape(segment)
	}

	return "/" + strings.Join(segments, "/"), nil
}

// climbs reports whether an escaped path has a . or .. segment.
func climbs(path string) bool {
	return slices.ContainsFunc(strings.Split(path, "/"), func(segment string) bool {
		return segment == "." || segment == ".."
	})
}

// reserveMu makes checking a grant's limits and recording the call one step,
// so concurrent calls can't all pass the check before any is recorded. Atom
// runs one server process.
var reserveMu sync.Mutex

// reserve finds the grant that allows the call and records the call against
// it before it goes out, so it counts toward the grant's limits at once.
func (c *connectorCall) reserve(ctx context.Context, proxy bool) error {
	reserveMu.Lock()
	defer reserveMu.Unlock()

	grant, err := authorizeConnectorCall(ctx, c.who, &c.connector, c.operation, proxy)
	if err != nil {
		return err
	}

	c.grant = grant
	c.record = models.ConnectorRequest{
		TeamID:      c.who.TeamID,
		ConnectorID: c.connector.ID,
		Caller:      c.who.Name,
		Method:      strings.ToUpper(cmpOrString(c.method, http.MethodGet)),
		Path:        c.path,
		BytesOut:    len(c.body),
		CreatedAt:   date.Now(ctx),
	}
	if c.operation != nil {
		c.record.OperationID = &c.operation.ID
	}
	if grant != nil {
		c.record.GrantID = &grant.ID
	}
	if c.who.Device != nil {
		c.record.DeviceID = &c.who.Device.ID
	}
	if err := model.Create(ctx, &c.record); err != nil {
		return fmt.Errorf("record connector request: %w", err)
	}

	return nil
}

// authorizeConnectorCall finds the grant that lets who make this call and
// still has room under its limits. An unrestricted caller needs none.
func authorizeConnectorCall(ctx context.Context, who ConnectorCaller, connector *models.Connector, op *models.ConnectorOperation, proxy bool) (*models.ConnectorGrant, error) {
	if who.Unrestricted {
		return nil, nil
	}

	grants, err := model.Query[models.ConnectorGrant]().
		WhereEq("team_id", who.TeamID).
		WhereEq("connector_id", connector.ID).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	var refusal error = ErrConnectorNotGranted
	for i := range grants {
		grant := &grants[i]
		if !grantCovers(*grant, who, op, proxy) {
			continue
		}

		now := date.Now(ctx)
		perMinute := cmpOr(grant.PerMinute, defaultGrantPerMinute)
		used, err := grantCalls(ctx, grant.ID, now.Add(-time.Minute))
		if err != nil {
			return nil, err
		}
		if used >= perMinute {
			refusal = ErrConnectorRateLimit
			continue
		}
		if grant.PerMonth > 0 {
			monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
			used, err := grantCalls(ctx, grant.ID, monthStart)
			if err != nil {
				return nil, err
			}
			if used >= grant.PerMonth {
				refusal = ErrConnectorBudget
				continue
			}
		}

		return grant, nil
	}

	return nil, refusal
}

func grantCovers(grant models.ConnectorGrant, who ConnectorCaller, op *models.ConnectorOperation, proxy bool) bool {
	if proxy {
		if !grant.AllowProxy || grant.OperationID != nil {
			return false
		}
	} else if grant.OperationID != nil && (op == nil || *grant.OperationID != op.ID) {
		return false
	}

	if who.Device == nil {
		return grant.APITokenID != nil && who.TokenID != nil && *grant.APITokenID == *who.TokenID
	}

	device := who.Device
	switch {
	case grant.APITokenID != nil:
		return false
	case grant.DeviceID != nil:
		return *grant.DeviceID == device.ID
	case grant.Fleet != nil:
		return *grant.Fleet == device.Fleet
	case grant.Tag != nil:
		return slices.Contains(device.DecodeTags(), *grant.Tag)
	default:
		return true
	}
}

func grantCalls(ctx context.Context, grantID int64, since time.Time) (int, error) {
	return model.Query[models.ConnectorRequest]().
		WhereEq("grant_id", grantID).
		WhereGe("created_at", since).
		Count(ctx)
}

func cmpOr(v, fallback int) int {
	if v > 0 {
		return v
	}

	return fallback
}

func clampInvokeBytes(requested, operationMax int) int {
	limit := cmpOr(requested, DefaultInvokeBytes)
	if operationMax > 0 {
		limit = min(limit, operationMax)
	}

	return min(limit, MaxInvokeBytes)
}

type connectorCall struct {
	connector   models.Connector
	operation   *models.ConnectorOperation
	grant       *models.ConnectorGrant
	who         ConnectorCaller
	method      string
	path        string
	query       url.Values
	body        []byte
	contentType string
	record      models.ConnectorRequest
}

type connectorResponse struct {
	status      int
	contentType string
	body        []byte
}

// do calls the provider with the connector's secret, then completes the
// record reserve made, even when the caller has gone away.
func (c connectorCall) do(ctx context.Context) (connectorResponse, error) {
	spanName := "connector " + c.connector.Name
	if c.operation != nil {
		spanName = "connector " + c.operation.Name
	}
	ctx, span := tracing.Start(ctx, spanName, "connector.name", c.connector.Name, "http.request.method", c.method)
	defer span.End()

	started := time.Now()
	res, err := c.send(ctx)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
	}

	outcome := db.Values{
		"status":      res.status,
		"duration_ms": time.Since(started).Milliseconds(),
		"bytes_in":    len(res.body),
	}
	if err != nil {
		outcome["error"] = err.Error()
	}
	keep := context.WithoutCancel(ctx)
	if updateErr := model.Update(keep, &c.record, outcome); updateErr != nil {
		return res, fmt.Errorf("record connector request: %w", updateErr)
	}
	pruneConnectorRequests(keep, c.record.CreatedAt)

	return res, err
}

func (c connectorCall) send(ctx context.Context) (connectorResponse, error) {
	method := strings.ToUpper(cmpOrString(c.method, http.MethodGet))
	target, err := url.Parse(strings.TrimRight(c.connector.BaseURL, "/") + c.path)
	if err != nil {
		return connectorResponse{}, fmt.Errorf("invalid path: %w", err)
	}
	query := url.Values{}
	for key, values := range c.query {
		query[key] = values
	}

	req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(c.body))
	if err != nil {
		return connectorResponse{}, fmt.Errorf("invalid request: %w", err)
	}
	if c.contentType != "" {
		req.Header.Set("Content-Type", c.contentType)
	}
	req.Header.Set("Accept", "application/json, text/*;q=0.9, */*;q=0.5")
	req.Header.Set("User-Agent", "Atom-Connector/1")

	secret := ""
	if c.connector.Secret != nil {
		secret = c.connector.Secret.Value
	}
	switch c.connector.AuthType {
	case models.ConnectorAuthBearer:
		req.Header.Set("Authorization", "Bearer "+secret)
	case models.ConnectorAuthHeader:
		req.Header.Set(c.connector.AuthName, secret)
	case models.ConnectorAuthQuery:
		query.Set(c.connector.AuthName, secret)
	case models.ConnectorAuthBasic:
		user, password, _ := strings.Cut(secret, ":")
		req.SetBasicAuth(user, password)
	}
	req.URL.RawQuery = query.Encode()

	res, err := services.From(ctx).Egress.Do(req)
	if err != nil {
		// A url.Error repeats the URL, which holds a query-parameter secret.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return connectorResponse{}, fmt.Errorf("%s did not answer in time", c.connector.Name)
		}
		return connectorResponse{}, fmt.Errorf("calling %s failed: %w", c.connector.Name, err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, maxConnectorResponse+1))
	if err != nil {
		return connectorResponse{status: res.StatusCode}, fmt.Errorf("reading %s's answer failed", c.connector.Name)
	}
	if len(body) > maxConnectorResponse {
		return connectorResponse{status: res.StatusCode}, fmt.Errorf("%s answered with more than %d bytes", c.connector.Name, maxConnectorResponse)
	}
	// Some providers echo the request, credential included, in their errors.
	if secret != "" {
		body = bytes.ReplaceAll(body, []byte(secret), []byte("[redacted]"))
		if c.connector.AuthType == models.ConnectorAuthBasic {
			encoded := base64.StdEncoding.EncodeToString([]byte(secret))
			body = bytes.ReplaceAll(body, []byte(encoded), []byte("[redacted]"))
			if _, password, ok := strings.Cut(secret, ":"); ok && password != "" {
				body = bytes.ReplaceAll(body, []byte(password), []byte("[redacted]"))
			}
		}
	}

	return connectorResponse{status: res.StatusCode, contentType: res.Header.Get("Content-Type"), body: body}, nil
}

func cmpOrString(v, fallback string) string {
	if v != "" {
		return v
	}

	return fallback
}

var placeholder = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}`)

// fillTemplate replaces each {{name}} in tpl with that argument as text,
// passed through escape when it is set.
func fillTemplate(tpl string, args map[string]any, escape func(string) string) (string, error) {
	var missing string
	out := placeholder.ReplaceAllStringFunc(tpl, func(match string) string {
		name := placeholder.FindStringSubmatch(match)[1]
		value, ok := args[name]
		if !ok {
			missing = name
			return ""
		}
		text := argText(value)
		if escape != nil {
			text = escape(text)
		}
		return text
	})
	if missing != "" {
		return "", fmt.Errorf("%w: %s is required", ErrInvokeArgs, missing)
	}

	return out, nil
}

// fillJSON fills a JSON body template. A string that is only a placeholder
// becomes the argument's own JSON value, so {"limit":"{{n}}"} sends a number.
func fillJSON(tpl any, args map[string]any) (any, error) {
	switch v := tpl.(type) {
	case string:
		if m := placeholder.FindStringSubmatch(v); m != nil && m[0] == v {
			value, ok := args[m[1]]
			if !ok {
				return nil, fmt.Errorf("%w: %s is required", ErrInvokeArgs, m[1])
			}
			return value, nil
		}
		return fillTemplate(v, args, nil)
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, value := range v {
			filled, err := fillJSON(value, args)
			if err != nil {
				return nil, err
			}
			out[key] = filled
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, value := range v {
			filled, err := fillJSON(value, args)
			if err != nil {
				return nil, err
			}
			out[i] = filled
		}
		return out, nil
	default:
		return v, nil
	}
}

func argText(value any) string {
	if s, ok := value.(string); ok {
		return s
	}
	b, _ := json.Marshal(value)

	return string(b)
}

// shapeResult picks resultPath out of a JSON answer and fits it in limit
// bytes. A failed call skips resultPath, so the caller sees the provider's
// error as it came.
func shapeResult(body []byte, contentType, resultPath string, limit int, ok bool) (any, bool, error) {
	isJSON := strings.Contains(contentType, "json") || json.Valid(body)
	if !isJSON || len(body) == 0 {
		return fitText(string(body), limit)
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return fitText(string(body), limit)
	}
	if ok && resultPath != "" {
		found, err := lookupPath(value, resultPath)
		if err != nil {
			return nil, false, err
		}
		value = found
	}

	if text, isText := value.(string); isText {
		return fitText(text, limit)
	}
	encoded, _ := json.Marshal(value)
	if len(encoded) <= limit {
		return json.RawMessage(encoded), false, nil
	}

	return fitText(string(encoded), limit)
}

func fitText(text string, limit int) (any, bool, error) {
	if len(text) <= limit {
		return text, false, nil
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}

	return text[:cut], true, nil
}

// lookupPath follows a dotted path such as choices.0.message.content.
func lookupPath(value any, path string) (any, error) {
	for _, part := range strings.Split(path, ".") {
		switch v := value.(type) {
		case map[string]any:
			next, ok := v[part]
			if !ok {
				return nil, fmt.Errorf("the answer has no %s", path)
			}
			value = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) {
				return nil, fmt.Errorf("the answer has no %s", path)
			}
			value = v[i]
		default:
			return nil, fmt.Errorf("the answer has no %s", path)
		}
	}

	return value, nil
}

var lastConnectorPrune atomic.Int64

// pruneConnectorRequests drops request records older than a week, at most
// once a minute.
func pruneConnectorRequests(ctx context.Context, now time.Time) {
	last := lastConnectorPrune.Load()
	if now.Sub(time.Unix(0, last)) < time.Minute || !lastConnectorPrune.CompareAndSwap(last, now.UnixNano()) {
		return
	}
	_, _ = model.Query[models.ConnectorRequest]().Where("created_at", "<", now.Add(-connectorRequestRetention)).Delete(ctx)
}
