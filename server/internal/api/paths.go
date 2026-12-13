package api

import (
	"net/http"
	"strconv"
)

// pathValueInt64 читает числовой параметр маршрута (например, workerId).
func pathValueInt64(r *http.Request, name string) (int64, error) {
	v := r.PathValue(name)
	if v == "" {
		return 0, nil
	}
	return strconv.ParseInt(v, 10, 64)
}
