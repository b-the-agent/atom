package services

import (
	"context"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/eventbus"
)

type Services struct {
	Bus *eventbus.Hub

	uiTokenMu sync.Mutex
	uiToken   string
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		Bus: eventbus.New(),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

func (s *Services) UIToken() string {
	s.uiTokenMu.Lock()
	defer s.uiTokenMu.Unlock()

	return s.uiToken
}

func (s *Services) SetUIToken(token string) {
	s.uiTokenMu.Lock()
	s.uiToken = token
	s.uiTokenMu.Unlock()
}
