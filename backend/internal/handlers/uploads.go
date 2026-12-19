package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shu-ping-d/shipping-tracker/backend/internal/auth"
	"github.com/shu-ping-d/shipping-tracker/backend/internal/storage"
)

type UploadHandler struct {
	Pool    *pgxpool.Pool
	Storage *storage.Storage
}

var photoKinds = map[string]bool{
	"item": true, "qr": true, "proof": true, "receipt": true,
}

var contentTypeExt = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/heic": ".heic",
}

func (h *UploadHandler) Presign(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	workspaceID := r.PathValue("id")
	if _, err := requireMember(r.Context(), h.Pool, workspaceID, userID); err != nil {
		writeError(w, http.StatusNotFound, "workspace not found")
		return
	}

	var req struct {
		Kind        string `json:"kind"`
		ContentType string `json:"contentType"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	ext, ok := contentTypeExt[req.ContentType]
	if !photoKinds[req.Kind] || !ok {
		writeError(w, http.StatusBadRequest, "invalid kind or contentType")
		return
	}

	key := storage.NewKey(workspaceID, req.Kind, ext)
	url, err := h.Storage.PresignPut(r.Context(), key, req.ContentType)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "presign upload")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"uploadUrl": url, "key": key})
}

// AttachShipmentPhoto 把上傳好的 key 寫進寄件的對應欄位。
// kind 決定欄位，欄位名稱來自白名單，不接受前端直接指定欄位名。
func (h *UploadHandler) AttachShipmentPhoto(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	shipmentID := r.PathValue("id")

	var req struct {
		Kind string `json:"kind"`
		Key  string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	column, ok := map[string]string{
		"item": "item_photo_key", "qr": "qr_photo_key", "proof": "proof_photo_key",
	}[req.Kind]
	if !ok || req.Key == "" {
		writeError(w, http.StatusBadRequest, "invalid kind or key")
		return
	}

	// key 必須屬於這個寄件所在的工作區，防止拿別人的 key 來綁。
	var workspaceID string
	err := h.Pool.QueryRow(r.Context(),
		`SELECT s.workspace_id::text FROM shipments s
		 JOIN workspace_members m ON m.workspace_id = s.workspace_id AND m.user_id = $2
		 WHERE s.id = $1`,
		shipmentID, userID,
	).Scan(&workspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "shipment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load shipment")
		return
	}
	if !strings.HasPrefix(req.Key, "workspaces/"+workspaceID+"/") {
		writeError(w, http.StatusBadRequest, "key does not belong to this workspace")
		return
	}

	// column 來自上面的白名單 map，不是使用者輸入，拼接是安全的；
	// 值本身仍然用參數化查詢。
	_, err = h.Pool.Exec(r.Context(),
		`UPDATE shipments SET `+column+` = $1, updated_at = now() WHERE id = $2`,
		req.Key, shipmentID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "attach photo")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}