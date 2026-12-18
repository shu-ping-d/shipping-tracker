package handlers

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shu-ping-d/shipping-tracker/backend/internal/auth"
)

type StatsHandler struct {
	Pool *pgxpool.Pool
}

// Summary 是首頁要的數字。未結算總額只算「已完成但還沒結算」的寄件工錢
// 加上「還沒結算」的報帳——待寄出的還沒賺到，不能先算進應收。
func (h *StatsHandler) Summary(w http.ResponseWriter, r *http.Request) {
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

	var resp struct {
		UnsettledShipmentCount int `json:"unsettledShipmentCount"`
		UnsettledPayCents      int `json:"unsettledPayCents"`
		UnsettledExpenseCount  int `json:"unsettledExpenseCount"`
		UnsettledExpenseCents  int `json:"unsettledExpenseCents"`
		UnsettledTotalCents    int `json:"unsettledTotalCents"`
		PendingCount           int `json:"pendingCount"`
		ShippedCount           int `json:"shippedCount"`
		TodayDoneCount         int `json:"todayDoneCount"`
	}
	// COALESCE 把「一筆都沒有時 SUM 回傳 NULL」變成 0。
	err := h.Pool.QueryRow(r.Context(),
		`SELECT
		   (SELECT count(*) FROM shipments
		     WHERE workspace_id = $1 AND status = 'done' AND settlement_id IS NULL),
		   (SELECT COALESCE(sum(fee_cents), 0) FROM shipments
		     WHERE workspace_id = $1 AND status = 'done' AND settlement_id IS NULL),
		   (SELECT count(*) FROM expenses
		     WHERE workspace_id = $1 AND settlement_id IS NULL),
		   (SELECT COALESCE(sum(amount_cents), 0) FROM expenses
		     WHERE workspace_id = $1 AND settlement_id IS NULL),
		   (SELECT count(*) FROM shipments
		     WHERE workspace_id = $1 AND status = 'pending'),
		   (SELECT count(*) FROM shipments
		     WHERE workspace_id = $1 AND status = 'shipped'),
		   (SELECT count(*) FROM shipments
		     WHERE workspace_id = $1 AND status = 'done'
		       AND shipment_date = (now() AT TIME ZONE 'Europe/London')::date)`,
		workspaceID,
	).Scan(
		&resp.UnsettledShipmentCount, &resp.UnsettledPayCents,
		&resp.UnsettledExpenseCount, &resp.UnsettledExpenseCents,
		&resp.PendingCount, &resp.ShippedCount, &resp.TodayDoneCount,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load summary")
		return
	}
	// 總額在 Go 裡相加，保證和上面兩個數字永遠一致。
	resp.UnsettledTotalCents = resp.UnsettledPayCents + resp.UnsettledExpenseCents
	writeJSON(w, http.StatusOK, resp)
}

// Stats 是統計頁：某個時間範圍內完成了幾件、工錢多少、報帳多少。
// 寄件用 shipment_date、報帳用 expense_date 當歸屬日期；
// 週用 date_trunc('week', ...) 從週一算起。
func (h *StatsHandler) Stats(w http.ResponseWriter, r *http.Request) {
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

	rangeName := r.URL.Query().Get("range")
	if rangeName == "" {
		rangeName = "month"
	}
	// 先把範圍換成一段固定的 SQL 日期條件。
	// 注意：這裡拼進 SQL 的是我們自己寫死的字串，不是使用者輸入，沒有注入風險；
	// 使用者輸入只用來選哪一段，選不到就回 400。
	var shipmentCond, expenseCond string
	today := `(now() AT TIME ZONE 'Europe/London')::date`
	switch rangeName {
	case "today":
		shipmentCond = `shipment_date = ` + today
		expenseCond = `expense_date = ` + today
	case "week":
		shipmentCond = `shipment_date >= date_trunc('week', ` + today + `)::date`
		expenseCond = `expense_date >= date_trunc('week', ` + today + `)::date`
	case "month":
		shipmentCond = `shipment_date >= date_trunc('month', ` + today + `)::date`
		expenseCond = `expense_date >= date_trunc('month', ` + today + `)::date`
	case "all":
		shipmentCond = `true`
		expenseCond = `true`
	default:
		writeError(w, http.StatusBadRequest, "range must be today, week, month or all")
		return
	}

	var resp struct {
		Range           string `json:"range"`
		CompletedCount  int    `json:"completedCount"`
		PayCents        int    `json:"payCents"`
		ExpenseCount    int    `json:"expenseCount"`
		ExpenseCents    int    `json:"expenseCents"`
		TotalCents      int    `json:"totalCents"`
	}
	err := h.Pool.QueryRow(r.Context(),
		`SELECT
		   (SELECT count(*) FROM shipments
		     WHERE workspace_id = $1 AND status = 'done' AND `+shipmentCond+`),
		   (SELECT COALESCE(sum(fee_cents), 0) FROM shipments
		     WHERE workspace_id = $1 AND status = 'done' AND `+shipmentCond+`),
		   (SELECT count(*) FROM expenses
		     WHERE workspace_id = $1 AND `+expenseCond+`),
		   (SELECT COALESCE(sum(amount_cents), 0) FROM expenses
		     WHERE workspace_id = $1 AND `+expenseCond+`)`,
		workspaceID,
	).Scan(&resp.CompletedCount, &resp.PayCents, &resp.ExpenseCount, &resp.ExpenseCents)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "load stats")
		return
	}
	resp.Range = rangeName
	resp.TotalCents = resp.PayCents + resp.ExpenseCents
	writeJSON(w, http.StatusOK, resp)
}