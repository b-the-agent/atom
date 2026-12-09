// Package mcp serves Atom to AI agents over the Model Context Protocol's
// Streamable HTTP transport. Each tool runs an Atom API request in process as
// the caller, so tools reach exactly what the caller's token reaches.
package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/web"
	"go.opentelemetry.io/otel/trace"

	"app/middleware"
	"app/services"
)

const (
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
)

// protocols lists the MCP revisions Atom speaks, newest first. Older ones
// batch messages, which Atom does not.
var protocols = []string{"2025-11-25", "2025-06-18"}

// apiTimeout bounds one tool call, a little past the longest a device function may take.
const apiTimeout = 75 * time.Second

type message struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Method  string `json:"method"`
	Params  struct {
		ProtocolVersion string         `json:"protocolVersion"`
		Name            string         `json:"name"`
		Arguments       map[string]any `json:"arguments"`
	} `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Store answers one JSON-RPC message. Atom keeps no session between messages,
// so it never streams and never needs a GET stream or a session ID.
func Store(r *web.Request) *web.Response {
	msg, err := r.Bind[message]()
	if err != nil || msg.JSONRPC != "2.0" {
		return reply(nil, nil, &rpcError{Code: codeInvalidRequest, Message: "Expected one JSON-RPC 2.0 message."})
	}

	// Notifications and the client's replies need no answer...
	if msg.ID == nil || msg.Method == "" {
		return web.NoContent().WithStatus(http.StatusAccepted)
	}

	switch msg.Method {
	case "initialize":
		return reply(msg.ID, initialize(r, msg.Params.ProtocolVersion), nil)
	case "ping":
		return reply(msg.ID, map[string]any{}, nil)
	case "tools/list":
		return reply(msg.ID, map[string]any{"tools": listTools(middleware.CallerFrom(r))}, nil)
	case "tools/call":
		result, rpcErr := callTool(r, msg.Params.Name, msg.Params.Arguments)
		return reply(msg.ID, result, rpcErr)
	default:
		return reply(msg.ID, nil, &rpcError{Code: codeMethodNotFound, Message: "Atom does not support " + msg.Method + "."})
	}
}

// RequireBearer turns away a request without a bearer token before the API's
// authentication runs, since MCP clients never sign in with a cookie. Its
// challenge points clients at the OAuth metadata, so they can sign in.
type RequireBearer struct{}

func (RequireBearer) Handle(r *web.Request, next web.Next) *web.Response {
	res := web.JSON(map[string]string{"message": "Sign in with OAuth, or send an Atom API token as a bearer token."}).
		WithStatus(http.StatusUnauthorized)
	if scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " "); strings.EqualFold(scheme, "Bearer") && strings.TrimSpace(token) != "" {
		res = next(r)
	}

	if res.Status == http.StatusUnauthorized {
		res.Header.Set("WWW-Authenticate", `Bearer resource_metadata="`+r.Root()+`/.well-known/oauth-protected-resource/mcp"`)
	}

	return res
}

func reply(id any, result any, rpcErr *rpcError) *web.Response {
	body := map[string]any{"jsonrpc": "2.0", "id": id}
	if rpcErr != nil {
		body["error"] = rpcErr
	} else {
		body["result"] = result
	}

	return web.JSON(body)
}

func initialize(r *web.Request, requested string) map[string]any {
	version := protocols[0]
	if slices.Contains(protocols, requested) {
		version = requested
	}

	caller := middleware.CallerFrom(r)

	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": "atom", "title": "Atom", "version": laravel.Version},
		"instructions": fmt.Sprintf("Atom is an IoT device cloud. You are connected to the team %q as %s, and every tool acts on that team only. "+
			"Devices hold variables, expose functions you can call while they are online, publish events, and stream telemetry. "+
			"Devices belong to fleets, Atom's equivalent of Particle products: firmware released to a fleet installs on every device in it except development devices. "+
			"Firmware releases also deploy to one device or a whole fleet over the air. "+
			"Start with list_devices; get_device returns what a device reports about itself. "+
			"call_api reaches any Atom API route the other tools do not cover.",
			caller.Team.Name, caller.Name()),
	}
}

func callTool(r *web.Request, name string, args map[string]any) (map[string]any, *rpcError) {
	t, ok := findTool(name)
	if !ok {
		return nil, &rpcError{Code: codeInvalidParams, Message: "Atom has no tool named " + name + "."}
	}
	if !middleware.CallerFrom(r).Can(t.Ability) {
		return toolResult(http.StatusForbidden, []byte(`{"message":"This token's scope does not allow `+name+`."}`)), nil
	}
	if args == nil {
		args = map[string]any{}
	}

	req, err := t.request(r, args)
	if err != nil {
		return toolResult(http.StatusUnprocessableEntity, mustJSON(map[string]string{"message": err.Error()})), nil
	}
	defer req.Body.Close()

	res := httptest.NewRecorder()
	services.From(r).App.ServeHTTP(res, req)

	return toolResult(res.Code, res.Body.Bytes()), nil
}

func toolResult(status int, body []byte) map[string]any {
	text := strings.TrimSpace(string(body))
	if text == "" {
		text = fmt.Sprintf(`{"status":%d}`, status)
	}

	result := map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": status >= http.StatusBadRequest,
	}
	var structured map[string]any
	if json.Unmarshal([]byte(text), &structured) == nil {
		// A preview's PNG goes to the model as an image, and the rest as text.
		if img, ok := structured["image"].(map[string]any); ok && img["type"] == "image/png" {
			data, _ := img["data"].(string)
			delete(structured, "image")
			result["content"] = []map[string]any{
				{"type": "image", "data": data, "mimeType": "image/png"},
				{"type": "text", "text": string(mustJSON(structured))},
			}
		}
		result["structuredContent"] = structured
	}

	return result
}

// request builds the API request a tool call stands for. It carries the
// caller's own credentials, so the API's middleware checks them as usual.
func (t tool) request(r *web.Request, args map[string]any) (*http.Request, error) {
	method, path, query, payload, err := t.target(args)
	if err != nil {
		return nil, err
	}
	if encoded := queryOf(query); encoded != "" {
		path += "?" + encoded
	}

	var body io.Reader = http.NoBody
	contentType := ""
	switch {
	case t.Upload != "":
		body, contentType, err = multipartOf(payload.(map[string]any), t.Upload)
	case payload != nil:
		var encoded []byte
		encoded, err = json.Marshal(payload)
		body, contentType = bytes.NewReader(encoded), "application/json"
	}
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(detached(r), method, "/api/v1"+path, body)
	if err != nil {
		return nil, fmt.Errorf("build api request: %w", err)
	}
	req.Header = r.Header.Clone()
	req.Header.Del("Cookie")
	req.Header.Del("Content-Length")
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Host = r.Host
	req.RemoteAddr = r.RemoteAddr
	req.TLS = r.TLS

	return req, nil
}

// detached keeps the MCP request's cancellation and trace but none of its
// other values, so the API request runs in a scope of its own.
func detached(r *web.Request) context.Context {
	ctx := trace.ContextWithSpanContext(context.Background(), trace.SpanContextFromContext(r))
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	context.AfterFunc(r, cancel)

	return ctx
}

// target works out the API route a call reaches: the tool's own route with
// the remaining arguments as its query or body, or for call_api, whatever
// route the arguments name.
func (t tool) target(args map[string]any) (method, path string, query map[string]any, body any, err error) {
	if t.Method == "" {
		method = strings.ToUpper(text(args["method"]))
		path = strings.TrimPrefix(text(args["path"]), "/api/v1")
		if !slices.Contains(apiMethods, method) {
			return "", "", nil, nil, fmt.Errorf("method must be one of %s", strings.Join(apiMethods, ", "))
		}
		if !strings.HasPrefix(path, "/") || strings.Contains(path, "..") || strings.ContainsAny(path, "?#") {
			return "", "", nil, nil, fmt.Errorf("path must be an Atom API path such as /devices/12, with query parameters in query")
		}
		if unanswerable(path) {
			return "", "", nil, nil, fmt.Errorf("%s streams or downloads, which a tool call cannot return", path)
		}
		query, _ = args["query"].(map[string]any)

		return method, path, query, args["body"], nil
	}

	path, rest, err := t.fillPath(args)
	if err != nil {
		return "", "", nil, nil, err
	}
	if t.Method == http.MethodGet || t.Method == http.MethodDelete {
		return t.Method, path, rest, nil, nil
	}

	return t.Method, path, nil, rest, nil
}

// unanswerable reports routes whose answer never ends or is a binary.
func unanswerable(path string) bool {
	path = strings.TrimSuffix(path, "/")

	return path == "/ws" || path == "/events/stream" || strings.HasPrefix(path, "/releases/") && strings.HasSuffix(path, "/binary")
}

// fillPath puts the arguments a path names into it and returns the others.
func (t tool) fillPath(args map[string]any) (string, map[string]any, error) {
	rest := make(map[string]any, len(args))
	for k, v := range args {
		rest[k] = v
	}

	var path strings.Builder
	for remaining := t.Path; remaining != ""; {
		before, after, found := strings.Cut(remaining, "{")
		path.WriteString(before)
		if !found {
			break
		}
		name, tail, _ := strings.Cut(after, "}")
		value, ok := rest[name]
		if !ok || value == nil || text(value) == "" {
			return "", nil, fmt.Errorf("%s is required", name)
		}
		delete(rest, name)
		path.WriteString(url.PathEscape(text(value)))
		remaining = tail
	}

	return path.String(), rest, nil
}

func queryOf(args map[string]any) string {
	values := url.Values{}
	for k, v := range args {
		if v != nil {
			values.Set(k, text(v))
		}
	}

	return values.Encode()
}

// multipartOf sends the base64 argument named file as the upload and the
// other arguments as form fields.
func multipartOf(args map[string]any, file string) (io.Reader, string, error) {
	encoded, _ := args[file].(string)
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) == 0 {
		return nil, "", fmt.Errorf("%s must be the file's bytes in standard base64", file)
	}

	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	filename, _ := args["filename"].(string)
	if filename == "" {
		filename = "firmware.bin"
	}
	part, err := form.CreateFormFile("file", filename)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(data); err != nil {
		return nil, "", err
	}
	for k, v := range args {
		if k == file || k == "filename" || v == nil {
			continue
		}
		if err := form.WriteField(k, text(v)); err != nil {
			return nil, "", err
		}
	}
	if err := form.Close(); err != nil {
		return nil, "", err
	}

	return &buf, form.FormDataContentType(), nil
}

// text writes an argument the way a URL or form field spells it, so 42 stays
// 42 rather than 4.2e+01.
func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return string(mustJSON(v))
	}
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
