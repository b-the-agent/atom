package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

var (
	ErrLedgerTooLarge = fmt.Errorf("ledger data is larger than %d bytes", MaxLedgerData)
	ErrLedgerSetMode  = errors.New("set_mode must be replace or merge")
)

// LedgerScopeValue names the instance of ledger that applies to device.
func LedgerScopeValue(ledger models.Ledger, device models.Device) string {
	switch ledger.Scope {
	case models.LedgerScopeDevice:
		return device.UID
	case models.LedgerScopeFleet:
		return device.Fleet
	default:
		return models.LedgerScopeTeam
	}
}

func FindLedgerInstance(ctx context.Context, ledger models.Ledger, scopeValue string) (models.LedgerInstance, error) {
	inst, err := model.Query[models.LedgerInstance]().
		WhereEq("ledger_id", ledger.ID).
		WhereEq("scope_value", scopeValue).
		First(ctx)
	if err != nil {
		return models.LedgerInstance{}, err
	}
	inst.Hydrate()

	return inst, nil
}

// SetLedgerInstance replaces or merges data into a ledger instance, creating it if needed.
func SetLedgerInstance(ctx context.Context, ledger models.Ledger, scopeValue string, data map[string]any, setMode, updatedBy string) (models.LedgerInstance, error) {
	if setMode == "" {
		setMode = "replace"
	}
	if setMode != "replace" && setMode != "merge" {
		return models.LedgerInstance{}, ErrLedgerSetMode
	}
	if data == nil {
		data = map[string]any{}
	}

	existing, err := FindLedgerInstance(ctx, ledger, scopeValue)
	var notFound *db.NotFoundError
	found := err == nil
	if err != nil && !errors.As(err, &notFound) {
		return models.LedgerInstance{}, fmt.Errorf("lookup ledger instance: %w", err)
	}

	if found && setMode == "merge" {
		merged := map[string]any{}
		_ = json.Unmarshal([]byte(existing.DataJSON), &merged)
		for k, v := range data {
			merged[k] = v
		}
		data = merged
	}

	encoded, err := json.Marshal(data)
	if err != nil {
		return models.LedgerInstance{}, fmt.Errorf("encode ledger data: %w", err)
	}
	if len(encoded) > MaxLedgerData {
		return models.LedgerInstance{}, ErrLedgerTooLarge
	}

	if found {
		err = model.Update(ctx, &existing, db.Values{"data_json": string(encoded), "updated_by": updatedBy})
		existing.Hydrate()

		return existing, err
	}

	inst := models.LedgerInstance{
		TeamID:     ledger.TeamID,
		LedgerID:   ledger.ID,
		ScopeValue: scopeValue,
		DataJSON:   string(encoded),
		UpdatedBy:  updatedBy,
	}
	if err := model.Create(ctx, &inst); err != nil {
		return models.LedgerInstance{}, fmt.Errorf("create ledger instance: %w", err)
	}
	inst.Hydrate()

	return inst, nil
}

func LedgerSyncFrame(ledger models.Ledger, inst models.LedgerInstance) map[string]any {
	return map[string]any{
		"type":       "ledger.sync",
		"name":       ledger.Name,
		"scope":      ledger.Scope,
		"data":       inst.Data,
		"updated_at": inst.UpdatedAt,
	}
}

// PushLedgerInstance sends a cloud-to-device ledger's new contents to the
// online devices it applies to.
func PushLedgerInstance(ctx context.Context, ledger models.Ledger, inst models.LedgerInstance) error {
	if ledger.Direction != models.LedgerCloudToDevice {
		return nil
	}

	q := model.Query[models.Device]().WhereEq("team_id", ledger.TeamID).WhereEq("online", true)
	switch ledger.Scope {
	case models.LedgerScopeDevice:
		q = q.WhereEq("uid", inst.ScopeValue)
	case models.LedgerScopeFleet:
		q = q.WhereEq("fleet", inst.ScopeValue)
	}

	devices, err := q.Get(ctx)
	if err != nil {
		return fmt.Errorf("load devices for ledger: %w", err)
	}

	bus := services.From(ctx).Bus
	frame := LedgerSyncFrame(ledger, inst)
	for _, d := range devices {
		bus.SendToDevice(d.ID, frame)
	}

	return nil
}

// SendLedgersToDevice syncs every cloud-to-device ledger instance that applies
// to device, as after device.hello.
func SendLedgersToDevice(ctx context.Context, device models.Device) {
	ledgers, err := model.Query[models.Ledger]().
		WhereEq("team_id", device.TeamID).
		WhereEq("direction", models.LedgerCloudToDevice).
		Get(ctx)
	if err != nil {
		return
	}

	bus := services.From(ctx).Bus
	for _, ledger := range ledgers {
		inst, err := FindLedgerInstance(ctx, ledger, LedgerScopeValue(ledger, device))
		if err != nil {
			continue
		}
		bus.SendToDevice(device.ID, LedgerSyncFrame(ledger, inst))
	}
}
