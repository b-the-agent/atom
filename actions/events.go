package actions

import (
	"context"
	"fmt"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

type PublishEventInput struct {
	TeamID         int64
	Name           string
	Data           string
	SourceDeviceID *int64
	SourceName     string
	Fleet          string
	TTLSeconds     int
	Private        bool
}

func PublishEvent(ctx context.Context, in PublishEventInput) (models.DeviceEvent, error) {
	fleet := in.Fleet
	if fleet == "" {
		fleet = "default"
	}

	ttl := in.TTLSeconds
	if ttl <= 0 {
		ttl = 60
	}

	sourceName := in.SourceName
	if sourceName == "" {
		sourceName = "api"
	}

	ev := models.DeviceEvent{
		TeamID:         in.TeamID,
		Name:           in.Name,
		Data:           in.Data,
		SourceDeviceID: in.SourceDeviceID,
		SourceName:     sourceName,
		Fleet:          fleet,
		TTLSeconds:     ttl,
		Private:        in.Private,
		PublishedAt:    date.Now(ctx),
	}
	if err := model.Create(ctx, &ev); err != nil {
		return models.DeviceEvent{}, fmt.Errorf("persist device event: %w", err)
	}

	services.From(ctx).Bus.Publish(ev)

	return ev, nil
}
