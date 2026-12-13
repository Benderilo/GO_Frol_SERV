package api

import (
	"net/http"
	"time"

	"github.com/Benderilo/GO_Frol_SERV/internal/store"
)

// Бот MAX: настройки, статистика и проверка ИИ. Настройки лежат в базе
// (bot_settings), поэтому приложение и сервер смотрят на одно и то же.

const zaiURL = "https://api.z.ai/api/paas/v4"
const zaiModel = "glm-5.3-flash"

func (a *API) aiOptions() map[string]store.AIOption {
	return map[string]store.AIOption{
		"ollama": {URL: a.cfg.AIURL, Model: a.cfg.AIModel, KeySet: a.cfg.AIKey != ""},
		"zai":    {URL: zaiURL, Model: zaiModel, KeySet: a.cfg.ZAIKey != ""},
		"openai": {},
	}
}

func (a *API) handleBot(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, err := a.store.BotSettings(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		stats, err := a.store.BotStats(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		recipients, err := a.store.StaffRecipients(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		out := map[string]any{
			"settings":      settings,
			"stats":         stats,
			"recipients":    recipients,
			"connected":     a.maxBot != nil,
			"bot":           "",
			"webhook":       false,
			"aiConfigured":  a.cfg.AIURL != "",
			"aiWorking":     false,
			"aiModel":       a.cfg.AIModel,
			"aiProvider":    a.cfg.AIProvider,
			"aiOptions":     a.aiOptions(),
		}
		if a.maxBot != nil {
			out["bot"] = a.maxBot.Name()
			out["webhook"] = a.maxBot.Webhook()
			out["aiConfigured"] = a.maxBot.AIConfigured()
			out["aiWorking"] = a.maxBot.AIWorking()
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPut:
		var body store.BotSettings
		if !decodeJSON(w, r, &body) {
			return
		}
		if err := a.store.SaveBotSettings(r.Context(), body); err != nil {
			writeStoreError(w, err)
			return
		}
		settings, err := a.store.BotSettings(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, settings)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method", "Такой метод не поддерживается")
	}
}

func (a *API) handleBotAITest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method", "Нужен POST")
		return
	}
	start := time.Now()
	out := map[string]any{"ok": false}
	if a.maxBot == nil {
		out["error"] = "Бот не настроен"
		writeJSON(w, http.StatusOK, out)
		return
	}
	reply, err := a.maxBot.TestAI(r.Context())
	out["ms"] = time.Since(start).Milliseconds()
	if err != nil {
		out["error"] = err.Error()
		out["provider"] = a.cfg.AIProvider
		out["model"] = a.cfg.AIModel
		writeJSON(w, http.StatusOK, out)
		return
	}
	out["ok"] = true
	out["reply"] = reply
	out["provider"] = a.cfg.AIProvider
	out["model"] = a.cfg.AIModel
	writeJSON(w, http.StatusOK, out)
}
