package actions

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const (
	oauthCodeLifetime    = 5 * time.Minute
	oauthAccessLifetime  = time.Hour
	oauthRefreshLifetime = 90 * 24 * time.Hour
)

// OAuthGrant is what a client gets for a code or a refresh token.
type OAuthGrant struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
	Permissions  []string
}

var (
	ErrOAuthRedirectInvalid = errors.New("redirect_uris must be absolute URLs without a fragment, over https unless they point at this machine")
	ErrOAuthGrantInvalid    = errors.New("authorization code is invalid, expired, or was issued to another client")
	ErrOAuthRefreshInvalid  = errors.New("refresh token is invalid, expired, revoked, or was issued to another client")
	ErrOAuthScopeInvalid    = errors.New("unknown scope")
)

// ParsePermissions reads an OAuth scope parameter, such as
// "devices:read devices:control", in the order models.Permissions lists them.
// An empty scope asks for the member's full reach.
func ParsePermissions(scope string) ([]string, error) {
	asked := strings.Fields(scope)
	for _, name := range asked {
		if !models.KnownPermission(name) {
			return nil, fmt.Errorf("%w: %s", ErrOAuthScopeInvalid, name)
		}
	}

	var permissions []string
	for _, p := range models.Permissions {
		if slices.Contains(asked, p.Name) {
			permissions = append(permissions, p.Name)
		}
	}

	return permissions, nil
}

// RegisterOAuthClient records a client that registered itself, as MCP clients
// do the first time they connect.
func RegisterOAuthClient(ctx context.Context, name string, redirectURIs []string) (models.OAuthClient, error) {
	if len(redirectURIs) == 0 || slices.ContainsFunc(redirectURIs, unsafeRedirect) {
		return models.OAuthClient{}, ErrOAuthRedirectInvalid
	}

	clientID, _, err := generateSecret("mcp_")
	if err != nil {
		return models.OAuthClient{}, err
	}
	encoded, err := json.Marshal(redirectURIs)
	if err != nil {
		return models.OAuthClient{}, fmt.Errorf("marshal redirect uris: %w", err)
	}

	client := models.OAuthClient{ClientID: clientID, Name: name, RedirectURIsJSON: string(encoded)}
	if err := model.Create(ctx, &client); err != nil {
		return models.OAuthClient{}, fmt.Errorf("create oauth client: %w", err)
	}

	return client, nil
}

func FindOAuthClient(ctx context.Context, clientID string) (models.OAuthClient, error) {
	return model.Query[models.OAuthClient]().WhereEq("client_id", clientID).First(ctx)
}

// IssueOAuthCode records a member's approval for a client to act on their
// team and returns the code the client's redirect carries.
func IssueOAuthCode(ctx context.Context, client models.OAuthClient, teamID, userID int64, redirectURI, codeChallenge string, permissions []string, fleetID *int64) (string, error) {
	now := date.Now(ctx)
	if _, err := model.Query[models.OAuthCode]().Where("expires_at", "<=", now).Delete(ctx); err != nil {
		return "", fmt.Errorf("prune oauth codes: %w", err)
	}

	plaintext, hash, err := generateSecret("code_")
	if err != nil {
		return "", err
	}

	code := models.OAuthCode{
		CodeHash:      hash,
		OAuthClientID: client.ID,
		TeamID:        teamID,
		UserID:        userID,
		RedirectURI:   redirectURI,
		CodeChallenge: codeChallenge,
		ExpiresAt:     now.Add(oauthCodeLifetime),
		FleetID:       fleetID,
	}
	if len(permissions) > 0 {
		code.PermissionsJSON = mustJSON(permissions)
	}
	if err := model.Create(ctx, &code); err != nil {
		return "", fmt.Errorf("create oauth code: %w", err)
	}

	return plaintext, nil
}

// RedeemOAuthCode trades a code for an access and a refresh token once,
// after the client proves with its PKCE verifier that it started this sign-in.
func RedeemOAuthCode(ctx context.Context, clientID, plaintext, redirectURI, verifier string) (OAuthGrant, error) {
	client, err := FindOAuthClient(ctx, clientID)
	if db.IsNotFound(err) {
		return OAuthGrant{}, ErrOAuthGrantInvalid
	}
	if err != nil {
		return OAuthGrant{}, err
	}

	code, err := model.Query[models.OAuthCode]().
		WhereEq("code_hash", HashToken(plaintext)).
		Where("expires_at", ">", date.Now(ctx)).
		First(ctx)
	if db.IsNotFound(err) {
		return OAuthGrant{}, ErrOAuthGrantInvalid
	}
	if err != nil {
		return OAuthGrant{}, err
	}

	// Any attempt spends the code, so a stolen one can't be retried with other guesses...
	spent, err := model.Query[models.OAuthCode]().WhereEq("id", code.ID).Delete(ctx)
	if err != nil {
		return OAuthGrant{}, fmt.Errorf("spend oauth code: %w", err)
	}
	if spent == 0 || code.OAuthClientID != client.ID || code.RedirectURI != redirectURI || !verifies(verifier, code.CodeChallenge) {
		return OAuthGrant{}, ErrOAuthGrantInvalid
	}

	member, err := FindMembership(ctx, code.UserID, code.TeamID)
	if db.IsNotFound(err) {
		return OAuthGrant{}, ErrOAuthGrantInvalid
	}
	if err != nil {
		return OAuthGrant{}, err
	}

	access, accessHash, err := generateSecret("dos_")
	if err != nil {
		return OAuthGrant{}, err
	}
	refresh, refreshHash, err := generateSecret("rt_")
	if err != nil {
		return OAuthGrant{}, err
	}

	now := date.Now(ctx)
	token := models.APIToken{
		TeamID:           code.TeamID,
		Name:             client.Name,
		Scope:            appTokenScope(member, code.FleetID),
		FleetID:          code.FleetID,
		CreatedBy:        &code.UserID,
		PermissionsJSON:  code.PermissionsJSON,
		TokenHash:        accessHash,
		ExpiresAt:        new(now.Add(oauthAccessLifetime)),
		OAuthClientID:    &client.ID,
		RefreshTokenHash: &refreshHash,
		RefreshExpiresAt: new(now.Add(oauthRefreshLifetime)),
	}
	if err := model.Create(ctx, &token); err != nil {
		return OAuthGrant{}, fmt.Errorf("create oauth token: %w", err)
	}
	token.Hydrate()

	return OAuthGrant{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(oauthAccessLifetime / time.Second), Permissions: token.Permissions}, nil
}

// RefreshOAuthToken gives a client a new access and refresh token for the
// same API token row, so its ID, and the connector grants that name it, stay.
// Each refresh token works once. A member who left the team can't refresh,
// and the token follows the member's current role.
func RefreshOAuthToken(ctx context.Context, clientID, plaintext string) (OAuthGrant, error) {
	now := date.Now(ctx)
	if _, err := model.Query[models.APIToken]().Where("refresh_expires_at", "<=", now).Delete(ctx); err != nil {
		return OAuthGrant{}, fmt.Errorf("prune oauth tokens: %w", err)
	}

	client, err := FindOAuthClient(ctx, clientID)
	if db.IsNotFound(err) {
		return OAuthGrant{}, ErrOAuthRefreshInvalid
	}
	if err != nil {
		return OAuthGrant{}, err
	}

	oldHash := HashToken(plaintext)
	token, err := model.Query[models.APIToken]().
		WhereEq("refresh_token_hash", oldHash).
		WhereEq("oauth_client_id", client.ID).
		First(ctx)
	if db.IsNotFound(err) {
		return OAuthGrant{}, ErrOAuthRefreshInvalid
	}
	if err != nil {
		return OAuthGrant{}, err
	}
	if token.CreatedBy == nil {
		return OAuthGrant{}, ErrOAuthRefreshInvalid
	}
	member, err := FindMembership(ctx, *token.CreatedBy, token.TeamID)
	if db.IsNotFound(err) {
		return OAuthGrant{}, ErrOAuthRefreshInvalid
	}
	if err != nil {
		return OAuthGrant{}, err
	}

	access, accessHash, err := generateSecret("dos_")
	if err != nil {
		return OAuthGrant{}, err
	}
	refresh, refreshHash, err := generateSecret("rt_")
	if err != nil {
		return OAuthGrant{}, err
	}

	// Matching the old refresh hash makes a second use of it, even a racing one, fail.
	rotated, err := model.Query[models.APIToken]().
		WhereEq("id", token.ID).
		WhereEq("refresh_token_hash", oldHash).
		Update(ctx, db.Values{
			"scope":              appTokenScope(member, token.FleetID),
			"token_hash":         accessHash,
			"expires_at":         now.Add(oauthAccessLifetime),
			"refresh_token_hash": refreshHash,
			"refresh_expires_at": now.Add(oauthRefreshLifetime),
		})
	if err != nil {
		return OAuthGrant{}, fmt.Errorf("rotate oauth token: %w", err)
	}
	if rotated == 0 {
		return OAuthGrant{}, ErrOAuthRefreshInvalid
	}
	token.Hydrate()

	return OAuthGrant{AccessToken: access, RefreshToken: refresh, ExpiresIn: int(oauthAccessLifetime / time.Second), Permissions: token.Permissions}, nil
}

// verifies checks a PKCE S256 verifier against the challenge it hashes to.
func verifies(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	expected := base64.RawURLEncoding.EncodeToString(sum[:])

	return subtle.ConstantTimeCompare([]byte(expected), []byte(challenge)) == 1
}

func unsafeRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Fragment != "" || u.Opaque != "" {
		return true
	}

	switch scheme := strings.ToLower(u.Scheme); scheme {
	case "https":
		return u.Host == ""
	case "http":
		return !models.IsLoopback(u)
	case "javascript", "data", "file", "vbscript", "blob", "about", "ftp", "ws", "wss", "gopher", "ldap":
		return true
	default:
		// Desktop apps such as Cursor return to a scheme of their own...
		return u.Host == ""
	}
}

// appTokenScope is how far an app's token reaches: the member's role, but no
// further than Operate when the member confined it to one fleet, as for any
// fleet token.
func appTokenScope(member models.TeamMember, fleetID *int64) string {
	if fleetID != nil {
		return models.TokenScopeFleet
	}

	return memberTokenScope(member)
}
