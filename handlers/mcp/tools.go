package mcp

import (
	"net/http"

	"app/middleware"
)

// tool is one MCP tool and the Atom API route it calls. Arguments named in
// Path fill it; the rest become the query of a GET or DELETE and the JSON
// body of anything else. A tool without a Method is call_api, whose
// arguments name the route.
type tool struct {
	Name        string
	Title       string
	Description string
	Ability     middleware.Ability
	Method      string
	Path        string
	Params      []param
	// Upload names the base64 argument sent as a multipart file.
	Upload string

	ReadOnly    bool
	Destructive bool
}

type param struct {
	Name        string
	Type        string
	Description string
	Required    bool
	Enum        []any
}

var apiMethods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

var (
	deviceParam  = param{Name: "device", Type: "integer", Description: "The device's numeric ID, from list_devices.", Required: true}
	releaseParam = param{Name: "release", Type: "integer", Description: "The release's numeric ID, from list_releases.", Required: true}
)

var tools = []tool{
	{
		Name: "list_devices", Title: "List devices", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/devices",
		Description: "List the team's devices with their fleet, platform, firmware version, online state, functions, variables, and the info they report about themselves.",
		Params: []param{
			{Name: "fleet", Type: "string", Description: "Only devices in this fleet."},
		},
	},
	{
		Name: "get_device", Title: "Get a device", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/devices/{device}",
		Description: "Get one device, including its variables, callable functions, metadata, and its latest reported info such as chip, memory, signal strength, and uptime.",
		Params:      []param{deviceParam},
	},
	{
		Name: "refresh_device_info", Title: "Refresh device info", Ability: middleware.Operate,
		Method: http.MethodPost, Path: "/devices/{device}/info",
		Description: "Ask an online device to report its info now. The answer arrives within a few seconds; read it with get_device.",
		Params:      []param{deviceParam},
	},
	{
		Name: "register_device", Title: "Register a device", Ability: middleware.Operate,
		Method: http.MethodPost, Path: "/devices",
		Description: "Register a new device. Returns the device and its device token, shown only once, which the firmware uses to connect.",
		Params: []param{
			{Name: "name", Type: "string", Description: "A name people recognize, up to 120 characters.", Required: true},
			{Name: "fleet", Type: "string", Description: "Fleet to put it in. Defaults to default."},
			{Name: "platform", Type: "string", Description: "Hardware platform such as esp32 or argon. Defaults to generic."},
			{Name: "firmware_version", Type: "string", Description: "The firmware version it runs. Defaults to 0.0.0."},
			{Name: "metadata", Type: "object", Description: "Free-form key-value metadata."},
		},
	},
	{
		Name: "update_device", Title: "Update a device", Ability: middleware.Operate,
		Method: http.MethodPatch, Path: "/devices/{device}",
		Description: "Change a device's name, fleet, platform, firmware version, declared functions, or metadata. Only the fields you pass change.",
		Params: []param{
			deviceParam,
			{Name: "name", Type: "string", Description: "New name."},
			{Name: "fleet", Type: "string", Description: "Move it to this fleet."},
			{Name: "platform", Type: "string", Description: "New platform."},
			{Name: "firmware_version", Type: "string", Description: "New firmware version."},
			{Name: "functions", Type: "array", Description: "Names of the functions the device exposes."},
			{Name: "metadata", Type: "object", Description: "Replaces the device's metadata."},
		},
	},
	{
		Name: "delete_device", Title: "Delete a device", Ability: middleware.Operate, Destructive: true,
		Method: http.MethodDelete, Path: "/devices/{device}",
		Description: "Delete a device with its variables, telemetry, and device token. It can no longer connect.",
		Params:      []param{deviceParam},
	},
	{
		Name: "list_device_variables", Title: "List device variables", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/devices/{device}/variables",
		Description: "Read every variable a device has published or been given, as a key-value map.",
		Params:      []param{deviceParam},
	},
	{
		Name: "set_device_variable", Title: "Set a device variable", Ability: middleware.Operate,
		Method: http.MethodPut, Path: "/devices/{device}/variables/{key}",
		Description: "Set one of a device's variables to any JSON value.",
		Params: []param{
			deviceParam,
			{Name: "key", Type: "string", Description: "Variable name.", Required: true},
			{Name: "value", Description: "The new value: a string, number, boolean, object, or array.", Required: true},
		},
	},
	{
		Name: "call_device_function", Title: "Call a device function", Ability: middleware.Operate,
		Method: http.MethodPost, Path: "/devices/{device}/functions/{name}",
		Description: "Run a function on an online device and wait for its return value. get_device lists the functions it exposes. Fails when the device is offline or does not answer in time.",
		Params: []param{
			deviceParam,
			{Name: "name", Type: "string", Description: "Function name.", Required: true},
			{Name: "arg", Type: "string", Description: "The string argument the function receives."},
			{Name: "timeout_ms", Type: "integer", Description: "How long to wait for the answer, up to 60000. Defaults to 10000."},
		},
	},
	{
		Name: "get_device_telemetry", Title: "Get device telemetry", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/devices/{device}/telemetry",
		Description: "Read a device's recent telemetry: log lines, spans, and sensor and system readings by channel (including the GPIO scope on the io channel).",
		Params: []param{
			deviceParam,
			{Name: "minutes", Type: "integer", Description: "How far back to read.", Enum: []any{15, 60}},
		},
	},
	{
		Name: "list_events", Title: "List events", Ability: middleware.Connect, ReadOnly: true,
		Method: http.MethodGet, Path: "/events",
		Description: "List recent events that devices and people published, newest first.",
		Params: []param{
			{Name: "prefix", Type: "string", Description: "Only events whose name starts with this."},
			{Name: "fleet", Type: "string", Description: "Only events in this fleet."},
			{Name: "device_id", Type: "integer", Description: "Only events this device published."},
			{Name: "limit", Type: "integer", Description: "At most this many, up to 200. Defaults to 50."},
		},
	},
	{
		Name: "publish_event", Title: "Publish an event", Ability: middleware.Connect,
		Method: http.MethodPost, Path: "/events",
		Description: "Publish an event that subscribed devices and open consoles receive.",
		Params: []param{
			{Name: "name", Type: "string", Description: "Event name, such as alerts/temperature.", Required: true},
			{Name: "data", Type: "string", Description: "Event payload."},
			{Name: "fleet", Type: "string", Description: "Deliver only to this fleet."},
			{Name: "ttl_seconds", Type: "integer", Description: "How long the event stays relevant."},
			{Name: "private", Type: "boolean", Description: "Publish it as a private event."},
		},
	},
	{
		Name: "list_releases", Title: "List firmware releases", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/releases",
		Description: "List firmware releases, newest first, with version, platform, fleet, size, and SHA-256.",
		Params: []param{
			{Name: "fleet", Type: "string", Description: "Only releases for this fleet."},
			{Name: "platform", Type: "string", Description: "Only releases for this platform."},
		},
	},
	{
		Name: "get_release", Title: "Get a firmware release", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/releases/{release}",
		Description: "Get one firmware release.",
		Params:      []param{releaseParam},
	},
	{
		Name: "upload_release", Title: "Upload a firmware release", Ability: middleware.Operate,
		Method: http.MethodPost, Path: "/releases", Upload: "binary_base64",
		Description: "Upload a firmware binary as a new release, ready to deploy. Suits small binaries; the atom CLI uploads large ones.",
		Params: []param{
			{Name: "version", Type: "string", Description: "Release version, such as 1.4.0.", Required: true},
			{Name: "binary_base64", Type: "string", Description: "The firmware binary in standard base64.", Required: true},
			{Name: "filename", Type: "string", Description: "The binary's file name. Defaults to firmware.bin."},
			{Name: "platform", Type: "string", Description: "Platform it builds for. Defaults to esp32."},
			{Name: "fleet", Type: "string", Description: "Fleet it targets. Defaults to default."},
			{Name: "notes", Type: "string", Description: "Release notes."},
		},
	},
	{
		Name: "delete_release", Title: "Delete a firmware release", Ability: middleware.Operate, Destructive: true,
		Method: http.MethodDelete, Path: "/releases/{release}",
		Description: "Delete a firmware release and its binary.",
		Params:      []param{releaseParam},
	},
	{
		Name: "list_ota_deployments", Title: "List OTA deployments", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/ota",
		Description: "List over-the-air firmware deployments and their status, newest first.",
		Params: []param{
			{Name: "device_id", Type: "integer", Description: "Only deployments to this device."},
			{Name: "release_id", Type: "integer", Description: "Only deployments of this release."},
			{Name: "limit", Type: "integer", Description: "At most this many, up to 200. Defaults to 50."},
		},
	},
	{
		Name: "deploy_firmware", Title: "Deploy firmware to a device", Ability: middleware.Operate,
		Method: http.MethodPost, Path: "/devices/{device}/ota",
		Description: "Flash a firmware release to one device over the air. An online device starts at once; an offline one updates when it reconnects.",
		Params: []param{
			deviceParam,
			{Name: "release_id", Type: "integer", Description: "The release to install, from list_releases.", Required: true},
		},
	},
	{
		Name: "deploy_firmware_to_fleet", Title: "Deploy firmware to a fleet", Ability: middleware.Operate,
		Method: http.MethodPost, Path: "/fleets/{fleet}/ota",
		Description: "Flash a firmware release to every device in a fleet over the air.",
		Params: []param{
			{Name: "fleet", Type: "string", Description: "Fleet name.", Required: true},
			{Name: "release_id", Type: "integer", Description: "The release to install, from list_releases.", Required: true},
			{Name: "online_only", Type: "boolean", Description: "Skip devices that are offline now."},
		},
	},
	{
		Name: "list_api_tokens", Title: "List API tokens", Ability: middleware.Manage, ReadOnly: true,
		Method: http.MethodGet, Path: "/tokens",
		Description: "List the team's API tokens with their scope and when each was last used.",
	},
	{
		Name: "create_api_token", Title: "Create an API token", Ability: middleware.Manage,
		Method: http.MethodPost, Path: "/tokens",
		Description: "Create an API token. Returns its plaintext once. Admin tokens manage the team, fleet tokens operate devices, and device tokens let one device connect.",
		Params: []param{
			{Name: "name", Type: "string", Description: "What the token is for.", Required: true},
			{Name: "scope", Type: "string", Description: "Defaults to admin.", Enum: []any{"admin", "fleet", "device"}},
			{Name: "device_id", Type: "integer", Description: "The device a device token belongs to. Required for device tokens only."},
		},
	},
	{
		Name: "revoke_api_token", Title: "Revoke an API token", Ability: middleware.Manage, Destructive: true,
		Method: http.MethodDelete, Path: "/tokens/{token}",
		Description: "Revoke an API token so it stops working at once.",
		Params: []param{
			{Name: "token", Type: "integer", Description: "The token's numeric ID, from list_api_tokens.", Required: true},
		},
	},
	{
		Name: "get_team", Title: "Get the team", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/team",
		Description: "Get the team this connection acts for.",
	},
	{
		Name: "rename_team", Title: "Rename the team", Ability: middleware.Manage,
		Method: http.MethodPatch, Path: "/team",
		Description: "Rename the team.",
		Params: []param{
			{Name: "name", Type: "string", Description: "New name, up to 80 characters.", Required: true},
		},
	},
	{
		Name: "list_members", Title: "List team members", Ability: middleware.Operate, ReadOnly: true,
		Method: http.MethodGet, Path: "/members",
		Description: "List the team's members with their name, email, and role (owner, admin, or member).",
	},
	{
		Name: "change_member_role", Title: "Change a member's role", Ability: middleware.Manage,
		Method: http.MethodPatch, Path: "/members/{member}",
		Description: "Make a member an admin or a plain member. Demoting an admin revokes the API tokens and invitations they issued. The owner's role never changes.",
		Params: []param{
			{Name: "member", Type: "integer", Description: "The membership's numeric ID, from list_members.", Required: true},
			{Name: "role", Type: "string", Description: "New role.", Required: true, Enum: []any{"admin", "member"}},
		},
	},
	{
		Name: "remove_member", Title: "Remove a member", Ability: middleware.Manage, Destructive: true,
		Method: http.MethodDelete, Path: "/members/{member}",
		Description: "Remove someone from the team and revoke the API tokens and invitations they issued. The owner cannot be removed.",
		Params: []param{
			{Name: "member", Type: "integer", Description: "The membership's numeric ID, from list_members.", Required: true},
		},
	},
	{
		Name: "list_invitations", Title: "List invitations", Ability: middleware.Manage, ReadOnly: true,
		Method: http.MethodGet, Path: "/invitations",
		Description: "List invitations that have not expired or been used.",
	},
	{
		Name: "create_invitation", Title: "Invite someone", Ability: middleware.Manage,
		Method: http.MethodPost, Path: "/invitations",
		Description: "Create a one-time invitation link to join the team, valid for 7 days. Returns the link to send to the person.",
		Params: []param{
			{Name: "role", Type: "string", Description: "The role they join with.", Required: true, Enum: []any{"admin", "member"}},
		},
	},
	{
		Name: "revoke_invitation", Title: "Revoke an invitation", Ability: middleware.Manage, Destructive: true,
		Method: http.MethodDelete, Path: "/invitations/{invitation}",
		Description: "Revoke an invitation so its link stops working.",
		Params: []param{
			{Name: "invitation", Type: "integer", Description: "The invitation's numeric ID, from list_invitations.", Required: true},
		},
	},
	{
		Name: "call_api", Title: "Call the Atom API", Ability: middleware.Connect, Destructive: true,
		Description: "Call any route of the Atom REST API (under /api/v1) as yourself, for anything the other tools do not cover.",
		Params: []param{
			{Name: "method", Type: "string", Description: "HTTP method.", Required: true, Enum: []any{"GET", "POST", "PUT", "PATCH", "DELETE"}},
			{Name: "path", Type: "string", Description: "Path under /api/v1, such as /devices/12/variables.", Required: true},
			{Name: "query", Type: "object", Description: "Query string parameters."},
			{Name: "body", Description: "JSON request body."},
		},
	},
}

func findTool(name string) (tool, bool) {
	for _, t := range tools {
		if t.Name == name {
			return t, true
		}
	}

	return tool{}, false
}

// listTools describes the tools the caller may use, so an agent never sees
// one its token cannot run.
func listTools(caller middleware.Caller) []map[string]any {
	listed := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		if caller.Can(t.Ability) {
			listed = append(listed, t.describe())
		}
	}

	return listed
}

func (t tool) describe() map[string]any {
	properties := map[string]any{}
	required := []string{}
	for _, p := range t.Params {
		schema := map[string]any{"description": p.Description}
		if p.Type != "" {
			schema["type"] = p.Type
		}
		if p.Enum != nil {
			schema["enum"] = p.Enum
		}
		properties[p.Name] = schema
		if p.Required {
			required = append(required, p.Name)
		}
	}

	return map[string]any{
		"name":        t.Name,
		"title":       t.Title,
		"description": t.Description,
		"inputSchema": map[string]any{"type": "object", "properties": properties, "required": required},
		"annotations": map[string]any{
			"title":           t.Title,
			"readOnlyHint":    t.ReadOnly,
			"destructiveHint": t.Destructive,
			"openWorldHint":   false,
		},
	}
}
