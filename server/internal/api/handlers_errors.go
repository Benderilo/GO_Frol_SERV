package api

import (
	"net/http"
	"sync"
	"time"
)

// Журнал ошибок сервера: держим последние строки в памяти, чтобы приложение
// могло их показать. В базе их нет — это диагностика происходящего, а не учёт.

type errorEntry struct {
	ID     int64  `json:"id"`
	Time   string `json:"time"`
	Level  string `json:"level"`
	Source string `json:"source"`
	Text   string `json:"text"`
	Detail string `json:"detail"`
	Where  string `json:"where"`
}

type errorLog struct {
	mu     sync.Mutex
	next   int64
	Items  []errorEntry
	maxLen int
}

func newErrorLog() *errorLog {
	return &errorLog{maxLen: 200}
}

func (l *errorLog) add(level, source, text, detail, where string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next++
	e := errorEntry{
		ID:     l.next,
		Time:   time.Now().UTC().Format(time.RFC3339),
		Level:  level,
		Source: source,
		Text:   text,
		Detail: detail,
		Where:  where,
	}
	l.Items = append([]errorEntry{e}, l.Items...)
	if len(l.Items) > l.maxLen {
		l.Items = l.Items[:l.maxLen]
	}
}

func (l *errorLog) list() []errorEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]errorEntry, len(l.Items))
	copy(out, l.Items)
	return out
}

func (l *errorLog) clear() {
	l.mu.Lock()
	l.Items = nil
	l.mu.Unlock()
}

type errorEntryBody struct {
	Level  string `json:"level"`
	Source string `json:"source"`
	Text   string `json:"text"`
	Detail string `json:"detail"`
	Where  string `json:"where"`
}

func (a *API) handleErrors(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		items := a.errors.list()
		writeJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})
	case http.MethodPost:
		var body errorEntryBody
		if !decodeJSON(w, r, &body) {
			return
		}
		if body.Level == "" {
			body.Level = "error"
		}
		if body.Source == "" {
			body.Source = "server"
		}
		a.errors.add(body.Level, body.Source, body.Text, body.Detail, body.Where)
		writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
	case http.MethodDelete:
		a.errors.clear()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method", "Такой метод не поддерживается")
	}
}
