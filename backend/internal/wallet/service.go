package wallet

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
)

type Service struct {
	db *pgxpool.Pool
}

type Balance struct {
	Balance float64 `json:"balance"`
}

type Transaction struct {
	ID          int64     `json:"id"`
	Amount      float64   `json:"amount"`
	Type        string    `json:"type"`
	Source      string    `json:"source"`
	OfferID     *int64    `json:"offer_id,omitempty"`
	OfferName   string    `json:"offer_name"`
	OfferIcon   string    `json:"offer_icon"`
	GoalID      *int64    `json:"goal_id,omitempty"`
	GoalTitle   string    `json:"goal_title"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

type TransactionResponse struct {
	Transactions []Transaction `json:"transactions"`
	Total        int           `json:"total"`
	Page         int           `json:"page"`
	Limit        int           `json:"limit"`
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) BalanceHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		balance, err := s.GetBalance(r.Context(), userID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to load wallet"})
			return
		}
		writeJSON(w, http.StatusOK, balance)
	})
}

func (s *Service) TransactionsHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := auth.UserIDFromContext(r.Context())
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
			return
		}
		transactionType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
		if transactionType == "all" {
			transactionType = ""
		}
		if transactionType != "" && transactionType != "credit" && transactionType != "debit" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "type must be credit, debit, or all"})
			return
		}
		page, limit, err := pagination(r)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		result, err := s.ListTransactions(r.Context(), userID, transactionType, page, limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to load transactions"})
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}

func (s *Service) GetBalance(ctx context.Context, userID string) (Balance, error) {
	var result Balance
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE(balance, 0)
		FROM wallets
		WHERE user_id = $1
	`, userID).Scan(&result.Balance)
	return result, err
}

func (s *Service) ListTransactions(
	ctx context.Context,
	userID, transactionType string,
	page, limit int,
) (TransactionResponse, error) {
	var total int
	if err := s.db.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM transactions
		WHERE user_id = $1
		  AND ($2 = '' OR transaction_type = $2)
	`, userID, transactionType).Scan(&total); err != nil {
		return TransactionResponse{}, err
	}

	rows, err := s.db.Query(ctx, `
		SELECT
			t.id, t.amount, t.transaction_type, t.source,
			t.offer_id, COALESCE(o.name, ''), COALESCE(o.icon_url, ''),
			t.goal_id, COALESCE(g.title, ''), t.description,
			t.created_at
		FROM transactions t
		LEFT JOIN offers o ON o.id = t.offer_id
		LEFT JOIN offer_goals g ON g.id = t.goal_id
		WHERE t.user_id = $1
		  AND ($2 = '' OR t.transaction_type = $2)
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $3 OFFSET $4
	`, userID, transactionType, limit, (page-1)*limit)
	if err != nil {
		return TransactionResponse{}, err
	}
	defer rows.Close()

	result := TransactionResponse{
		Transactions: make([]Transaction, 0),
		Total:        total,
		Page:         page,
		Limit:        limit,
	}
	for rows.Next() {
		var transaction Transaction
		if err := rows.Scan(
			&transaction.ID,
			&transaction.Amount,
			&transaction.Type,
			&transaction.Source,
			&transaction.OfferID,
			&transaction.OfferName,
			&transaction.OfferIcon,
			&transaction.GoalID,
			&transaction.GoalTitle,
			&transaction.Description,
			&transaction.CreatedAt,
		); err != nil {
			return TransactionResponse{}, err
		}
		result.Transactions = append(result.Transactions, transaction)
	}
	return result, rows.Err()
}

func pagination(r *http.Request) (int, int, error) {
	page, limit := 1, 20
	var err error
	if value := r.URL.Query().Get("page"); value != "" {
		page, err = strconv.Atoi(value)
		if err != nil || page < 1 {
			return 0, 0, strconv.ErrSyntax
		}
	}
	if value := r.URL.Query().Get("limit"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 50 {
			return 0, 0, strconv.ErrRange
		}
	}
	return page, limit, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
