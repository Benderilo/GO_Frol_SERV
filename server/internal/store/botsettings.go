package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// BotSettings — настройки бота MAX: имя, приветствие, стиль ИИ и что бот
// делает сам. Одна строка на всю базу.
type BotSettings struct {
	AIEnabled        bool                          `json:"aiEnabled"`
	Name             string                        `json:"name"`
	Greeting         string                        `json:"greeting"`
	AIStyle          string                        `json:"aiStyle"`
	GroupsEnabled    bool                          `json:"groupsEnabled"`
	RemindersEnabled bool                          `json:"remindersEnabled"`
	OfferObjects     bool                          `json:"offerObjects"`
	AIProvider       string                        `json:"aiProvider"`
	AIProviders      map[string]AIProviderSettings `json:"aiProviders"`
}

// AIProviderSettings — настройки конкретного провайдера ИИ. Ключ не отдаём:
// приложению достаточно знать, что он есть.
type AIProviderSettings struct {
	Key    string `json:"-"`
	KeySet bool   `json:"keySet"`
	Model  string `json:"model"`
	URL    string `json:"url"`
}

// DefaultBotSettings — настройки по умолчанию (до первого сохранения из приложения).
func DefaultBotSettings() BotSettings { return defaultBotSettings() }

func defaultBotSettings() BotSettings {
	return BotSettings{
		AIEnabled:        true,
		Name:             "Олег",
		GroupsEnabled:    true,
		RemindersEnabled: true,
		OfferObjects:     true,
		AIProviders:      map[string]AIProviderSettings{},
	}
}

func (s *Store) BotSettings(ctx context.Context) (BotSettings, error) {
	out := DefaultBotSettings()
	var providers string
	err := s.db.QueryRowContext(ctx,
		`SELECT ai_enabled, name, greeting, ai_style, groups_enabled, reminders_enabled,
		        offer_objects, ai_provider, ai_providers
		 FROM bot_settings WHERE id = 1`).
		Scan(&out.AIEnabled, &out.Name, &out.Greeting, &out.AIStyle, &out.GroupsEnabled,
			&out.RemindersEnabled, &out.OfferObjects, &out.AIProvider, &providers)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return BotSettings{}, err
	}
	if providers != "" {
		_ = json.Unmarshal([]byte(providers), &out.AIProviders)
	}
	if out.AIProviders == nil {
		out.AIProviders = map[string]AIProviderSettings{}
	}
	return out, nil
}

// BotStats — сколько диалогов и заявок прошло через бота.
type BotStats struct {
	Dialogs       int    `json:"dialogs"`
	Requests30d   int    `json:"requests30d"`
	RequestsTotal int    `json:"requestsTotal"`
	LastRequestAt string `json:"lastRequestAt"`
	LastActivity  string `json:"lastActivityAt"`
}

func (s *Store) BotStats(ctx context.Context) (BotStats, error) {
	var out BotStats
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM max_dialogs`).Scan(&out.Dialogs); err != nil {
		return BotStats{}, err
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM requests`).Scan(&out.RequestsTotal); err != nil {
		return BotStats{}, err
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM requests WHERE created_at >= ?`,
		time.Now().AddDate(0, 0, -30).UTC().Format(time.RFC3339)).
		Scan(&out.Requests30d); err != nil {
		return BotStats{}, err
	}
	s.db.QueryRowContext(ctx,
		`SELECT MAX(created_at) FROM requests`).Scan(&out.LastRequestAt)
	s.db.QueryRowContext(ctx,
		`SELECT MAX(updated_at) FROM max_dialogs`).Scan(&out.LastActivity)
	return out, nil
}

// AIOption — настройки одного провайдера ИИ для приложения. Ключ не отдаём.
type AIOption struct {
	URL    string `json:"url"`
	Model  string `json:"model"`
	KeySet bool   `json:"keySet"`
}

func (s *Store) SaveBotSettings(ctx context.Context, in BotSettings) error {
	if in.AIProviders == nil {
		in.AIProviders = map[string]AIProviderSettings{}
	}
	providers, err := json.Marshal(in.AIProviders)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO bot_settings (id, ai_enabled, name, greeting, ai_style, groups_enabled,
		        reminders_enabled, offer_objects, ai_provider, ai_providers)
		 VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET ai_enabled = excluded.ai_enabled, name = excluded.name,
		        greeting = excluded.greeting, ai_style = excluded.ai_style,
		        groups_enabled = excluded.groups_enabled, reminders_enabled = excluded.reminders_enabled,
		        offer_objects = excluded.offer_objects, ai_provider = excluded.ai_provider,
		        ai_providers = excluded.ai_providers`,
		boolInt(in.AIEnabled), in.Name, in.Greeting, in.AIStyle, boolInt(in.GroupsEnabled),
		boolInt(in.RemindersEnabled), boolInt(in.OfferObjects), in.AIProvider, string(providers))
	return err
}
