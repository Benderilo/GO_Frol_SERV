package api

import (
	"context"
	"crypto/rand"
	"net/http"
	"sync"
	"time"
)

// Уведомления сотрудникам: кто получает сообщения бота о новых заявках и об
// ответах клиентов. Сотрудник входит в MAX кодом из приложения — код живёт
// недолго и только в памяти, в базе остаётся лишь сам получатель.

type staffCode struct {
	expiresAt time.Time
}

type staffCodeStore struct {
	mu    sync.Mutex
	codes map[string]staffCode
	ttl   time.Duration
}

func newStaffCodeStore() *staffCodeStore {
	return &staffCodeStore{codes: map[string]staffCode{}, ttl: 15 * time.Minute}
}

const staffCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func (s *staffCodeStore) issue() (string, time.Time) {
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	for i, b := range buf {
		buf[i] = staffCodeAlphabet[int(b)%len(staffCodeAlphabet)]
	}
	code := string(buf)
	expires := time.Now().Add(s.ttl)
	s.mu.Lock()
	s.codes[code] = staffCode{expiresAt: expires}
	s.mu.Unlock()
	return code, expires
}

func (s *staffCodeStore) resolve(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.codes[code]
	if !ok {
		return false
	}
	delete(s.codes, code) // код одноразовый
	if time.Now().After(c.expiresAt) {
		return false
	}
	return true
}

// ResolveStaffCode — часть maxbot.StaffResolver.
func (a *API) ResolveStaffCode(ctx context.Context, code string) bool {
	return a.staffCodes.resolve(code)
}

func (a *API) handleNotifyStatus(w http.ResponseWriter, r *http.Request) {
	recipients, err := a.store.StaffRecipients(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := map[string]any{
		"available": a.maxBot != nil,
		"bot":       "",
		"recipients": recipients,
	}
	if a.maxBot != nil {
		out["bot"] = a.maxBot.Name()
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) handleIssueStaffCode(w http.ResponseWriter, r *http.Request) {
	code, expires := a.staffCodes.issue()
	out := map[string]any{"code": code, "expiresAt": expires.UTC().Format(time.RFC3339)}
	if a.maxBot != nil {
		out["bot"] = a.maxBot.Name()
	}
	writeJSON(w, http.StatusCreated, out)
}

type recipientKindsBody struct {
	NotifyRequests bool `json:"notifyRequests"`
	NotifyReplies  bool `json:"notifyReplies"`
}

func (a *API) handleUpdateRecipient(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	var body recipientKindsBody
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := a.store.SetRecipientKinds(r.Context(), id, body.NotifyRequests, body.NotifyReplies); err != nil {
		writeStoreError(w, err)
		return
	}
	rec, err := a.store.StaffRecipient(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (a *API) handleDeleteRecipient(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	if err := a.store.DeleteStaffRecipient(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
