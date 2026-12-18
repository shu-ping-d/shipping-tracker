package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shu-ping-d/shipping-tracker/backend/internal/auth"
)

type ExpenseHandler struct {
	Pool *pgxpool.Pool
}

func parseAmountToCents(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("amount is required")
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || (hasDot && (frac == "" || len(frac) > 2)) {
		return 0, fmt.Errorf("amount must look like 3 or 3.99")
	}
	// 只允許數字，擋掉負號、逗號、貨幣符號等雜訊。
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("amount must be a number")
		}
	}
	pounds, err := strconv.Atoi(whole)
	if err != nil {
		return 0, fmt.Errorf("amount is too large")
	}
	cents := 0
	if hasDot {
		fracPadded := (frac + "00")[:2]
		cents, _ = strconv.Atoi(fracPadded)
	}
	total := pounds*100 + cents
	if total <= 0 {
		return 0, fmt.Errorf("amount must be greater than 0")
	}
	return total, nil
}

type expenseResponse struct {
	ID              string    `json:"id"`
	WorkspaceID     string    `json:"workspaceId"`
	Title           string    `json:"title"`
	AmountCents     int       `json:"amountCents"`
	ExpenseDate     string    `json:"expenseDate"`
	ReceiptPhotoKey *string   `json:"receiptPhotoKey"`
	SettlementID    *string   `json:"settlementId"`
	CreatedBy       string    `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
}

const expenseColumns = `
	e.id::text, e.workspace_id::text, e.title, e.amount_cents,
	e.expense_date::text, e.receipt_photo_key,
	e.settlement_id::text, e.created_by::text, e.created_at`

func scanExpense(row rowScanner) (expenseResponse, error) {
	var e expenseResponse
	err := row.Scan(
		&e.ID, &e.WorkspaceID, &e.Title, &e.AmountCents,
		&e.ExpenseDate, &e.ReceiptPhotoKey,
		&e.SettlementID, &e.CreatedBy, &e.CreatedAt,
	)
	return e, err
}

// 和 4A 的 loadForMember 同一個道理：JOIN 成員表，非成員查不到、回 404。
func (h *ExpenseHandler) loadForMember(r *http.Request, expenseID, userID string) (expenseResponse, error) {
	row := h.Pool.QueryRow(r.Context(),
		`SELECT `+expenseColumns+`
		 FROM expenses e
		 JOIN workspace_members m
		   ON m.workspace_id = e.workspace_id AND m.user_id = $2
		 WHERE e.id = $1`,
		expenseID, userID,
	)
	return scanExpense(row)
}

func (h *ExpenseHandler) Create(w http.ResponseWriter, r *http.Request) {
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
		Title       string  `json:"title"`
		Amount      string  `json:"amount"`
		ExpenseDate *string `json:"expenseDate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	amountCents, err := parseAmountToCents(req.Amount)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var expenseDate *time.Time
	if req.ExpenseDate != nil && *req.ExpenseDate != "" {
		parsed, err := time.Parse("2006-01-02", *req.ExpenseDate)
		if err != nil {
			writeError(w, http.StatusBadRequest, "expenseDate must be YYYY-MM-DD")
			return
		}
		expenseDate = &parsed
	}

	row := h.Pool.QueryRow(r.Context(),
		`INSERT INTO expenses (workspace_id, title, amount_cents, expense_date, created_by)
		 VALUES ($1, $2, $3, COALESCE($4::date, (now() AT TIME ZONE 'Europe/London')::date), $5)
		 RETURNING `+strings.ReplaceAll(expenseColumns, "e.", ""),
		workspaceID, req.Title, amountCents, expenseDate, userID,
	)
	expense, err := scanExpense(row)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create expense")
		return
	}
	writeJSON(w, http.StatusCreated, expense)
}

func (h *ExpenseHandler) List(w http.ResponseWriter, r *http.Request) {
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
		`SELECT `+expenseColumns+`
		 FROM expenses e
		 WHERE e.workspace_id = $1
		 ORDER BY e.expense_date DESC, e.created_at DESC`,
		workspaceID,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load expenses")
		return
	}
	defer rows.Close()

	expenses := []expenseResponse{}
	for rows.Next() {
		expense, err := scanExpense(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "load expenses")
			return
		}
		expenses = append(expenses, expense)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "load expenses")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"expenses": expenses})
}

func (h *ExpenseHandler) Update(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	expense, err := h.loadForMember(r, r.PathValue("id"), userID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		writeError(w, http.StatusNotFound, "expense not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load expense")
		return
	}
	// 已結算的報帳和寄件一樣鎖定：改了金額，結算總額就對不起來。
	if expense.SettlementID != nil {
		writeError(w, http.StatusConflict, "expense already settled")
		return
	}

	var req struct {
		Title       *string `json:"title"`
		Amount      *string `json:"amount"`
		ExpenseDate *string `json:"expenseDate"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	title := expense.Title
	if req.Title != nil {
		title = strings.TrimSpace(*req.Title)
		if title == "" {
			writeError(w, http.StatusBadRequest, "title is required")
			return
		}
	}
	amountCents := expense.AmountCents
	if req.Amount != nil {
		parsed, err := parseAmountToCents(*req.Amount)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		amountCents = parsed
	}
	expenseDate := expense.ExpenseDate
	if req.ExpenseDate != nil {
		if _, err := time.Parse("2006-01-02", *req.ExpenseDate); err != nil {
			writeError(w, http.StatusBadRequest, "expenseDate must be YYYY-MM-DD")
			return
		}
		expenseDate = *req.ExpenseDate
	}

	row := h.Pool.QueryRow(r.Context(),
		`UPDATE expenses
		 SET title = $2, amount_cents = $3, expense_date = $4::date
		 WHERE id = $1
		 RETURNING `+strings.ReplaceAll(expenseColumns, "e.", ""),
		expense.ID, title, amountCents, expenseDate,
	)
	updated, err := scanExpense(row)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "update expense")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *ExpenseHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	expense, err := h.loadForMember(r, r.PathValue("id"), userID)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		writeError(w, http.StatusNotFound, "expense not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load expense")
		return
	}
	if expense.SettlementID != nil {
		writeError(w, http.StatusConflict, "expense already settled")
		return
	}

	if _, err := h.Pool.Exec(r.Context(),
		`DELETE FROM expenses WHERE id = $1`, expense.ID,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "delete expense")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}