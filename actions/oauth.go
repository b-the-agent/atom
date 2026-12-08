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

const oauthCodeLifetime = 5 * time.Minute

var (
	ErrOAuthRedirectInvalid = errors.New("redirect_uris must be absolute URLs without a fragment, over https unless they point at this machine")
	ErrOAuthGrantInvalid    = errors.New("authorization code is invalid, expired, or was issued to another client")
)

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
func IssueOAuthCode(ctx context.Context, client models.OAuthClient, teamID, userID int64, redirectURI, codeChallenge string) (string, error) {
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
	}
	if err := model.Create(ctx, &code); err != nil {
		return "", fmt.Errorf("create oauth code: %w", err)
	}

	return plaintext, nil
}

// RedeemOAuthCode trades a code for an API token once, after the client
// proves with its PKCE verifier that it started this sign-in.
func RedeemOAuthCode(ctx context.Context, clientID, plaintext, redirectURI, verifier string) (string, error) {
	client, err := FindOAuthClient(ctx, clientID)
	if db.IsNotFound(err) {
		return "", ErrOAuthGrantInvalid
	}
	if err != nil {
		return "", err
	}

	code, err := model.Query[models.OAuthCode]().
		WhereEq("code_hash", HashToken(plaintext)).
		Where("expires_at", ">", date.Now(ctx)).
		First(ctx)
	if db.IsNotFound(err) {
		return "", ErrOAuthGrantInvalid
	}
	if err != nil {
		return "", err
	}

	// Any attempt spends the code, so a stolen one can't be retried with other guesses...
	spent, err := model.Query[models.OAuthCode]().WhereEq("id", code.ID).Delete(ctx)
	if err != nil {
		return "", fmt.Errorf("spend oauth code: %w", err)
	}
	if spent == 0 || code.OAuthClientID != client.ID || code.RedirectURI != redirectURI || !verifies(verifier, code.CodeChallenge) {
		return "", ErrOAuthGrantInvalid
	}

	token, _, err := createMemberToken(ctx, code.UserID, code.TeamID, client.Name+" (MCP)")
	if db.IsNotFound(err) {
		return "", ErrOAuthGrantInvalid
	}

	return token, err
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
