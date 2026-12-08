package actions

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

const localUITokenName = "local-dashboard"

func HashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))

	return hex.EncodeToString(sum[:])
}

func GenerateToken() (plaintext, hash string, err error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("generate token bytes: %w", err)
	}

	plaintext = "dos_" + hex.EncodeToString(b[:])

	return plaintext, HashToken(plaintext), nil
}

func CreateToken(ctx context.Context, name, scope string, deviceID *int64) (models.APIToken, string, error) {
	plaintext, hash, err := GenerateToken()
	if err != nil {
		return models.APIToken{}, "", err
	}

	token := models.APIToken{
		Name:      name,
		TokenHash: hash,
		Scope:     scope,
		DeviceID:  deviceID,
	}
	if err := model.Create(ctx, &token); err != nil {
		return models.APIToken{}, "", fmt.Errorf("create api token: %w", err)
	}

	return token, plaintext, nil
}

// EnsureLocalUIToken returns a valid admin token for the control-plane web UI,
// creating or rotating the local dashboard token once per process boot.
func EnsureLocalUIToken(ctx context.Context) (string, error) {
	svc := services.From(ctx)
	if cached := svc.UIToken(); cached != "" {
		exists, err := model.Query[models.APIToken]().
			WhereEq("token_hash", HashToken(cached)).
			Exists(ctx)
		if err == nil && exists {
			return cached, nil
		}
	}

	plaintext, hash, err := GenerateToken()
	if err != nil {
		return "", err
	}

	existing, err := model.Query[models.APIToken]().
		WhereEq("name", localUITokenName).
		WhereEq("scope", models.TokenScopeAdmin).
		First(ctx)
	if err == nil {
		if err := model.Update(ctx, &existing, db.Values{"token_hash": hash}); err != nil {
			return "", fmt.Errorf("rotate local UI token: %w", err)
		}
		svc.SetUIToken(plaintext)

		return plaintext, nil
	}

	var notFound *db.NotFoundError
	if !errors.As(err, &notFound) {
		return "", fmt.Errorf("lookup local UI token: %w", err)
	}

	token := models.APIToken{
		Name:      localUITokenName,
		TokenHash: hash,
		Scope:     models.TokenScopeAdmin,
	}
	if err := model.Create(ctx, &token); err != nil {
		return "", fmt.Errorf("create local UI token: %w", err)
	}

	svc.SetUIToken(plaintext)

	return plaintext, nil
}
