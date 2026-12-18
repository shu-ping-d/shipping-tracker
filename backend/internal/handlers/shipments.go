package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shu-ping-d/shipping-tracker/backend/internal/auth"
)

type ShipmentHandler struct {
	Pool *pgxpool.Pool
}

// requireMember 查使用者在工作區的角色；不是成員時回傳 pgx.ErrNoRows，
// handler 統一轉成 404，不洩漏工作區存不存在。
func requireMember(ctx context.Context, pool *pgxpool.Pool, workspaceID, userID string) (string, error) {
	var role string
	err := pool.QueryRow(ctx,
		`SELECT role FROM workspace_members
		 WHERE workspace_id = $1 AND user_id = $2`,
		workspaceID, userID,
	).Scan(&role)
	return role, err
}

type shipmentResponse struct {
	ID            string     `json:"id"`
	WorkspaceID   string     `json:"workspaceId"`
	Title         *string    `json:"title"`
	Note          string     `json:"note"`
	Status        string     `json:"status"`
	ItemPhotoKey  *string    `json:"itemPhotoKey"`
	QRPhotoKey    *string    `json:"qrPhotoKey"`
	ProofPhotoKey *string    `json:"proofPhotoKey"`
	FeeCents      int        `json:"feeCents"`
	ShipmentDate  string     `json:"shipmentDate"`
	CompletedAt   *time.Time `json:"completedAt"`
	SettlementID  *string    `json:"settlementId"`
	CreatedBy     string     `json:"createdBy"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

// 所有寄件查詢共用同一份欄位清單，避免每個 handler 寫一份、之後漏改。
const shipmentColumns = `
	s.id::text, s.workspace_id::text, s.title, s.note, s.status,
	s.item_photo_key, s.qr_photo_key, s.proof_photo_key,
	s.fee_cents, s.shipment_date::text, s.completed_at,
	s.settlement_id::text, s.created_by::text, s.created_at, s.updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanShipment(row rowScanner) (shipmentResponse, error) {
	var s shipmentResponse
	err := row.Scan(
		&s.ID, &s.WorkspaceID, &s.Title, &s.Note, &s.Status,
		&s.ItemPhotoKey, &s.QRPhotoKey, &s.ProofPhotoKey,
		&s.FeeCents, &s.ShipmentDate, &s.CompletedAt,
		&s.SettlementID, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt,
	)
	return s, err
}

// isInvalidUUID：路徑裡貼了不是 uuid 的 id 時，PostgreSQL 會回 22P02。
// 對外一律當作「找不到」，不把資料庫錯誤原文丟給前端。
func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

// loadForMember 只回傳「操作者是所屬工作區成員」的寄件。
// 不是成員、或寄件不存在，都回 pgx.ErrNoRows，handler 統一回 404。
func (h *ShipmentHandler) loadForMember(r *http.Request, shipmentID, userID string) (shipmentResponse, error) {
	row := h.Pool.QueryRow(r.Context(),
		`SELECT `+shipmentColumns+`
		 FROM shipments s
		 JOIN workspace_members m
		   ON m.workspace_id = s.workspace_id AND m.user_id = $2
		 WHERE s.id = $1`,
		shipmentID, userID,
	)
	return scanShipment(row)
}

func (h *ShipmentHandler) Create(w http.ResponseWriter, r *http.Request) {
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
		Title        *string `json:"title"`
		Note         string  `json:"note"`
		ShipmentDate *string `json:"shipmentDate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	// 名稱選填：沒填或空白就存 NULL，前端顯示「未命名物品」，靠照片辨認。
	if req.Title != nil {
		trimmed := strings.TrimSpace(*req.Title)
		if trimmed == "" {
			req.Title = nil
		} else {
			req.Title = &trimmed
		}
	}
	req.Note = strings.TrimSpace(req.Note)

	var shipmentDate *time.Time
	if req.ShipmentDate != nil && *req.ShipmentDate != "" {
		parsed, err := time.Parse("2006-01-02", *req.ShipmentDate)
		if err != nil {
			writeError(w, http.StatusBadRequest, "shipmentDate must be YYYY-MM-DD")
			return
		}
		shipmentDate = &parsed
	}

	// fee_cents 直接複製工作區當下的 rate_cents（快照）。
	// 用 INSERT ... SELECT 一次完成，不用先查再寫、也不會有競態問題。
	row := h.Pool.QueryRow(r.Context(),
		`INSERT INTO shipments (workspace_id, title, note, fee_cents, shipment_date, created_by)
		 SELECT $1, $2, $3, w.rate_cents, COALESCE($4::date, CURRENT_DATE), $5
		 FROM workspaces w WHERE w.id = $1
		 RETURNING `+strings.ReplaceAll(shipmentColumns, "s.", ""),
		workspaceID, req.Title, req.Note, shipmentDate, userID,
	)
	shipment, err := scanShipment(row)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create shipment")
		return
	}
	writeJSON(w, http.StatusCreated, shipment)
}

func (h *ShipmentHandler) List(w http.ResponseWriter, r *http.Request) {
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

	status := r.URL.Query().Get("status")
	if status != "" && status != "pending" && status != "shipped" && status != "done" {
		writeError(w, http.StatusBadRequest, "status must be pending, shipped or done")
		return
	}

	// $2 為空字串時代表不篩選，一條 SQL 處理兩種情況。
	rows, err := h.Pool.Query(r.Context(),
		`SELECT `+shipmentColumns+`
		 FROM shipments s
		 WHERE s.workspace_id = $1 AND ($2 = '' OR s.status = $2)
		 ORDER BY s.shipment_date DESC, s.created_at DESC`,
		workspaceID, status,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load shipments")
		return
	}
	defer rows.Close()

	shipments := []shipmentResponse{}
	for rows.Next() {
		shipment, err := scanShipment(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "load shipments")
			return
		}
		shipments = append(shipments, shipment)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "load shipments")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"shipments": shipments})
}

func (h *ShipmentHandler) Get(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	shipment, err := h.loadForMember(r, r.PathValue("id"), userID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		writeError(w, http.StatusNotFound, "shipment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load shipment")
		return
	}
	writeJSON(w, http.StatusOK, shipment)
}

func (h *ShipmentHandler) Update(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	shipment, err := h.loadForMember(r, r.PathValue("id"), userID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		writeError(w, http.StatusNotFound, "shipment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load shipment")
		return
	}

	// PATCH 用指標區分「沒送這個欄位」和「送了空值」：
	// title 送 "" 代表把名稱清掉（變回未命名），沒送則維持原值。
	var req struct {
		Title        *string `json:"title"`
		Note         *string `json:"note"`
		ShipmentDate *string `json:"shipmentDate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	title := shipment.Title
	if req.Title != nil {
		trimmed := strings.TrimSpace(*req.Title)
		if trimmed == "" {
			title = nil
		} else {
			title = &trimmed
		}
	}
	note := shipment.Note
	if req.Note != nil {
		note = strings.TrimSpace(*req.Note)
	}
	shipmentDate := shipment.ShipmentDate
	if req.ShipmentDate != nil {
		if _, err := time.Parse("2006-01-02", *req.ShipmentDate); err != nil {
			writeError(w, http.StatusBadRequest, "shipmentDate must be YYYY-MM-DD")
			return
		}
		shipmentDate = *req.ShipmentDate
	}

	row := h.Pool.QueryRow(r.Context(),
		`UPDATE shipments
		 SET title = $2, note = $3, shipment_date = $4::date, updated_at = now()
		 WHERE id = $1
		 RETURNING `+strings.ReplaceAll(shipmentColumns, "s.", ""),
		shipment.ID, title, note, shipmentDate,
	)
	updated, err := scanShipment(row)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update shipment")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

var allowedTransitions = map[string][]string{
	"pending": {"shipped", "done"},
	"shipped": {"pending", "done"},
	"done":    {"pending", "shipped"},
}

func (h *ShipmentHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	shipment, err := h.loadForMember(r, r.PathValue("id"), userID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		writeError(w, http.StatusNotFound, "shipment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load shipment")
		return
	}
	if shipment.SettlementID != nil {
		writeError(w, http.StatusConflict, "shipment already settled")
		return
	}

	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	allowed := false
	for _, next := range allowedTransitions[shipment.Status] {
		if req.Status == next {
			allowed = true
		}
	}
	if !allowed {
		writeError(w, http.StatusBadRequest, "invalid status transition")
		return
	}

	row := h.Pool.QueryRow(r.Context(),
		`UPDATE shipments
		 SET status = $2,
		     completed_at = CASE WHEN $2 = 'done' THEN now() ELSE NULL END,
		     updated_at = now()
		 WHERE id = $1
		 RETURNING `+strings.ReplaceAll(shipmentColumns, "s.", ""),
		shipment.ID, req.Status,
	)
	updated, err := scanShipment(row)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update status")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *ShipmentHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	shipment, err := h.loadForMember(r, r.PathValue("id"), userID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		writeError(w, http.StatusNotFound, "shipment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load shipment")
		return
	}
	if shipment.SettlementID != nil {
		writeError(w, http.StatusConflict, "shipment already settled")
		return
	}

	if _, err := h.Pool.Exec(r.Context(),
		`DELETE FROM shipments WHERE id = $1`, shipment.ID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "delete shipment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}