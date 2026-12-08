package actions

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"go.laravel.com/model"

	"app/models"
)

func HashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))

	return hex.EncodeToString(sum[:])
}

// CreateToken records createdBy so the token can be revoked when that member loses access.
func CreateToken(ctx context.Context, teamID int64, name, scope string, deviceID, createdBy *int64) (models.APIToken, string, error) {
	plaintext, hash, err := generateSecret("dos_")
	if err != nil {
		return models.APIToken{}, "", err
	}

	token := models.APIToken{
		TeamID:    teamID,
		Name:      name,
		TokenHash: hash,
		Scope:     scope,
		DeviceID:  deviceID,
		CreatedBy: createdBy,
	}
	if err := model.Create(ctx, &token); err != nil {
		return models.APIToken{}, "", fmt.Errorf("create api token: %w", err)
	}

	return token, plaintext, nil
}

func generateSecret(prefix string) (plaintext, hash string, err error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("generate secret: %w", err)
	}

	plaintext = prefix + hex.EncodeToString(b[:])

	return plaintext, HashToken(plaintext), nil
}
