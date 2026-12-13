package api

import (
	"net/http"
	"strings"
)

// QR по реквизитам: приложение показывает его клиенту, чтобы тот оплатил
// по счёту. Сервер хранит готовую строку платежа и разбирает её на поля.

type companyQRBody struct {
	Payload string `json:"payload"`
}

// parseQRFields разбивает «ST00012|Name=…|PersonalAcc=…» на поля.
func parseQRFields(payload string) map[string]string {
	fields := map[string]string{}
	for _, part := range strings.Split(payload, "|") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		fields[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return fields
}

func (a *API) handleCompanyQR(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		qr, set, err := a.store.CompanyQR(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		out := map[string]any{
			"set":    set,
			"kind":   "requisites",
			"fields": parseQRFields(qr.Payload),
		}
		if set {
			out["payload"] = qr.Payload
			out["updatedAt"] = qr.UpdatedAt
		}
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost, http.MethodPatch:
		var body companyQRBody
		if !decodeJSON(w, r, &body) {
			return
		}
		if strings.TrimSpace(body.Payload) == "" {
			writeError(w, http.StatusBadRequest, "bad_payload", "Строка платежа пуста")
			return
		}
		if err := a.store.SaveCompanyQR(r.Context(), body.Payload); err != nil {
			writeStoreError(w, err)
			return
		}
		qr, _, err := a.store.CompanyQR(r.Context())
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"set":       true,
			"payload":   qr.Payload,
			"kind":      "requisites",
			"fields":    parseQRFields(qr.Payload),
			"updatedAt": qr.UpdatedAt,
		})
	case http.MethodDelete:
		if err := a.store.DeleteCompanyQR(r.Context()); err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"set": false})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method", "Такой метод не поддерживается")
	}
}
