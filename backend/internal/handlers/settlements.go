package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shu-ping-d/shipping-tracker/backend/internal/auth"
)

type SettlementHandler struct {
	Pool *pgxpool.Pool
}

type settlementResponse struct {
	ID            string     `json:"id"`
	WorkspaceID   string     `json:"workspaceId"`
	TotalCents    int        `json:"totalCents"`
	ShipmentCount int        `json:"shipmentCount"`
	ExpenseCount  int        `json:"expenseCount"`
	CreatedBy     string     `json:"createdBy"`
	CreatedAt     time.Time  `json:"createdAt"`
	UndoneAt      *time.Time `json:"undoneAt"`
}

func (h *SettlementHandler) Create(w http.ResponseWriter, r *http.Request) {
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

	tx, err := h.Pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "begin transaction")
		return
	}
	defer tx.Rollback(r.Context())

	// 先算總額與件數。FOR UPDATE 鎖住這些列，避免結算進行到一半
	// 有人同時改狀態或新增，造成金額對不起來。
	var shipmentCount, shipmentTotal int
	err = tx.QueryRow(r.Context(),
		`SELECT count(*), COALESCE(sum(fee_cents), 0)
		 FROM shipments
		 WHERE workspace_id = $1 AND status = 'done' AND settlement_id IS NULL`,
		workspaceID,
	).Scan(&shipmentCount, &shipmentTotal)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "sum shipments")
		return
	}

	var expenseCount, expenseTotal int
	err = tx.QueryRow(r.Context(),
		`SELECT count(*), COALESCE(sum(amount_cents), 0)
		 FROM expenses
		 WHERE workspace_id = $1 AND settlement_id IS NULL`,
		workspaceID,
	).Scan(&expenseCount, &expenseTotal)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "sum expenses")
		return
	}

	total := shipmentTotal + expenseTotal
	if shipmentCount == 0 && expenseCount == 0 {
		writeError(w, http.StatusConflict, "nothing to settle")
		return
	}

	var settlement settlementResponse
	err = tx.QueryRow(r.Context(),
		`INSERT INTO settlements (workspace_id, total_cents, created_by)
		 VALUES ($1, $2, $3)
		 RETURNING id::text, workspace_id::text, total_cents, created_by::text, created_at, undone_at`,
		workspaceID, total, userID,
	).Scan(&settlement.ID, &settlement.WorkspaceID, &settlement.TotalCents,
		&settlement.CreatedBy, &settlement.CreatedAt, &settlement.UndoneAt)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create settlement")
		return
	}

	if _, err := tx.Exec(r.Context(),
		`UPDATE shipments SET settlement_id = $1, updated_at = now()
		 WHERE workspace_id = $2 AND status = 'done' AND settlement_id IS NULL`,
		settlement.ID, workspaceID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "mark shipments settled")
		return
	}

	if _, err := tx.Exec(r.Context(),
		`UPDATE expenses SET settlement_id = $1
		 WHERE workspace_id = $2 AND settlement_id IS NULL`,
		settlement.ID, workspaceID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "mark expenses settled")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "commit settlement")
		return
	}

	settlement.ShipmentCount = shipmentCount
	settlement.ExpenseCount = expenseCount
	writeJSON(w, http.StatusCreated, settlement)
}

func (h *SettlementHandler) List(w http.ResponseWriter, r *http.Request) {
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

	rows, err := h.Pool.Query(r.Context(),
		`SELECT s.id::text, s.workspace_id::text, s.total_cents,
		        (SELECT count(*) FROM shipments sh WHERE sh.settlement_id = s.id),
		        (SELECT count(*) FROM expenses e WHERE e.settlement_id = s.id),
		        s.created_by::text, s.created_at, s.undone_at
		 FROM settlements s
		 WHERE s.workspace_id = $1
		 ORDER BY s.created_at DESC`,
		workspaceID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list settlements")
		return
	}
	defer rows.Close()

	settlements := []settlementResponse{}
	for rows.Next() {
		var s settlementResponse
		if err := rows.Scan(&s.ID, &s.WorkspaceID, &s.TotalCents,
			&s.ShipmentCount, &s.ExpenseCount, &s.CreatedBy, &s.CreatedAt, &s.UndoneAt); err != nil {
			writeError(w, http.StatusInternalServerError, "list settlements")
			return
		}
		settlements = append(settlements, s)
	}
	writeJSON(w, http.StatusOK, map[string]any{"settlements": settlements})
}

func (h *SettlementHandler) Undo(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	settlementID := r.PathValue("id")

	tx, err := h.Pool.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "begin transaction")
		return
	}
	defer tx.Rollback(r.Context())

	// 只允許撤銷自己工作區、而且還沒被撤銷過的結算。
	var workspaceID string
	err = tx.QueryRow(r.Context(),
		`SELECT s.workspace_id::text
		 FROM settlements s
		 JOIN workspace_members m ON m.workspace_id = s.workspace_id AND m.user_id = $2
		 WHERE s.id = $1 AND s.undone_at IS NULL
		 FOR UPDATE OF s`,
		settlementID, userID,
	).Scan(&workspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "settlement not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load settlement")
		return
	}

	if _, err := tx.Exec(r.Context(),
		`UPDATE shipments SET settlement_id = NULL, updated_at = now()
		 WHERE settlement_id = $1`, settlementID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "unsettle shipments")
		return
	}
	if _, err := tx.Exec(r.Context(),
		`UPDATE expenses SET settlement_id = NULL WHERE settlement_id = $1`,
		settlementID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "unsettle expenses")
		return
	}
	if _, err := tx.Exec(r.Context(),
		`UPDATE settlements SET undone_at = now() WHERE id = $1`, settlementID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "undo settlement")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "commit undo")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}