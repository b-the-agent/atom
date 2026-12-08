package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

func GenerateDeviceUID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate device uid: %w", err)
	}

	return "dev_" + hex.EncodeToString(b[:]), nil
}

func LoadVariablesMap(ctx context.Context, deviceID int64) (map[string]any, error) {
	rows, err := model.Query[models.DeviceVariable]().
		WhereEq("device_id", deviceID).
		OrderBy("key").
		Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("load device variables: %w", err)
	}

	vars := make(map[string]any, len(rows))
	for _, row := range rows {
		vars[row.Key] = row.DecodeValue()
	}

	return vars, nil
}

func LoadVariablesForDevices(ctx context.Context, deviceIDs []int64) (map[int64]map[string]any, error) {
	result := make(map[int64]map[string]any, len(deviceIDs))
	if len(deviceIDs) == 0 {
		return result, nil
	}

	rows, err := model.Query[models.DeviceVariable]().
		WhereIn("device_id", deviceIDs).
		OrderBy("key").
		Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("load device variables batch: %w", err)
	}

	for _, row := range rows {
		if result[row.DeviceID] == nil {
			result[row.DeviceID] = make(map[string]any)
		}
		result[row.DeviceID][row.Key] = row.DecodeValue()
	}

	return result, nil
}

func HydrateDevice(ctx context.Context, d *models.Device) error {
	vars, err := LoadVariablesMap(ctx, d.ID)
	if err != nil {
		return err
	}
	d.Hydrate(vars)

	return nil
}

func HydrateDevices(ctx context.Context, devices []models.Device) error {
	ids := make([]int64, len(devices))
	for i := range devices {
		ids[i] = devices[i].ID
	}

	byDevice, err := LoadVariablesForDevices(ctx, ids)
	if err != nil {
		return err
	}

	for i := range devices {
		devices[i].Hydrate(byDevice[devices[i].ID])
	}

	return nil
}

func UpsertVariable(ctx context.Context, deviceID int64, key string, value any) (any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("marshal variable value: %w", err)
	}

	existing, err := model.Query[models.DeviceVariable]().
		WhereEq("device_id", deviceID).
		WhereEq("key", key).
		First(ctx)
	if err == nil {
		if err := model.Update(ctx, &existing, db.Values{"value_json": string(encoded)}); err != nil {
			return nil, fmt.Errorf("update device variable: %w", err)
		}

		return existing.DecodeValue(), nil
	}

	var notFound *db.NotFoundError
	if !errors.As(err, &notFound) {
		return nil, fmt.Errorf("lookup device variable: %w", err)
	}

	v := models.DeviceVariable{
		DeviceID:  deviceID,
		Key:       key,
		ValueJSON: string(encoded),
	}
	if err := model.Create(ctx, &v); err != nil {
		return nil, fmt.Errorf("create device variable: %w", err)
	}

	return v.DecodeValue(), nil
}
