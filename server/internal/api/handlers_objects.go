package api

import (
	"net/http"
	"strings"

	"github.com/Benderilo/GO_Frol_SERV/internal/store"
)

// Объекты — адреса, за которыми закреплены клиенты и заказы. У каждого объекта
// есть своя папка в «Файлах» (Объекты / <название>): чертежи, сметы, фото.

// objectsFolder находит или создаёт папку «Объекты» верхнего уровня.
func (a *API) objectsFolder(w http.ResponseWriter, r *http.Request) (*int64, bool) {
	ctx := r.Context()
	folders, err := a.store.Folders(ctx, nil)
	if err != nil {
		writeStoreError(w, err)
		return nil, false
	}
	for _, f := range folders {
		if f.Name == "Объекты" {
			id := f.ID
			return &id, true
		}
	}
	created, err := a.store.CreateFolder(ctx, nil, "Объекты")
	if err != nil {
		writeStoreError(w, err)
		return nil, false
	}
	id := created.ID
	return &id, true
}

// objectFolder создаёт папку объекта внутри «Объекты».
func (a *API) objectFolder(w http.ResponseWriter, r *http.Request, name string) (*int64, bool) {
	parent, ok := a.objectsFolder(w, r)
	if !ok {
		return nil, false
	}
	f, err := a.store.CreateFolder(r.Context(), parent, name)
	if err != nil {
		writeStoreError(w, err)
		return nil, false
	}
	id := f.ID
	return &id, true
}

func (a *API) handleListObjects(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.Objects(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q != "" {
		low := strings.ToLower(q)
		filtered := items[:0]
		for _, o := range items {
			if strings.Contains(strings.ToLower(o.Name), low) ||
				strings.Contains(strings.ToLower(o.Address), low) {
				filtered = append(filtered, o)
			}
		}
		items = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})
}

func (a *API) handleGetObject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	o, err := a.store.Object(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (a *API) handleCreateObject(w http.ResponseWriter, r *http.Request) {
	var body store.ObjectUpsert
	if !decodeJSON(w, r, &body) {
		return
	}
	o, err := a.store.CreateObject(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_object", err.Error())
		return
	}
	folderID, ok := a.objectFolder(w, r, o.Name)
	if !ok {
		return
	}
	if err := a.store.SetObjectFolder(r.Context(), o.ID, folderID); err != nil {
		writeStoreError(w, err)
		return
	}
	o, err = a.store.Object(r.Context(), o.ID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

func (a *API) handleUpdateObject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	var body store.ObjectUpsert
	if !decodeJSON(w, r, &body) {
		return
	}
	o, err := a.store.UpdateObject(r.Context(), id, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_object", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (a *API) handleDeleteObject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	if err := a.store.DeleteObject(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) handleObjectPayments(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	items, err := a.store.ObjectPayments(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})
}

type objectWorkerBody struct {
	WorkerID int64 `json:"workerId"`
}

func (a *API) handleAddObjectWorker(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	var body objectWorkerBody
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := a.store.AddObjectWorker(r.Context(), id, body.WorkerID); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true})
}

func (a *API) handleRemoveObjectWorker(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	workerID, err := pathValueInt64(r, "workerId")
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_worker", "Некорректный идентификатор сотрудника")
		return
	}
	if err := a.store.RemoveObjectWorker(r.Context(), id, workerID); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *API) handleObjectWorkers(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_id", "Некорректный идентификатор")
		return
	}
	items, err := a.store.ObjectWorkers(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})
}
