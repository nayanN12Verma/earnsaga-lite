package wallet

import (
	"context"
	"net/http"
	"strings"

	"github.com/go-kit/kit/endpoint"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/auth"
	"github.com/nayanN12Verma/earnsaga-lite/backend/internal/httpkit"
)

type transactionsRequest struct {
	TransactionType string
	Page            int
	Limit           int
}

func decodeTransactionsRequest(_ context.Context, r *http.Request) (any, error) {
	transactionType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	if transactionType == "all" {
		transactionType = ""
	}
	if transactionType != "" && transactionType != "credit" && transactionType != "debit" {
		return nil, httpkit.NewError(http.StatusBadRequest, "type must be credit, debit, or all")
	}
	page, limit, err := pagination(r)
	if err != nil {
		return nil, httpkit.NewError(http.StatusBadRequest, err.Error())
	}
	return transactionsRequest{TransactionType: transactionType, Page: page, Limit: limit}, nil
}

func decodeEmptyRequest(context.Context, *http.Request) (any, error) { return nil, nil }

func (s *Service) makeBalanceEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, _ any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		balance, err := s.GetBalance(ctx, userID)
		if err != nil {
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to load wallet")
		}
		return balance, nil
	}
}

func (s *Service) makeTransactionsEndpoint() endpoint.Endpoint {
	return func(ctx context.Context, request any) (any, error) {
		userID, _ := auth.UserIDFromContext(ctx)
		req := request.(transactionsRequest)
		result, err := s.ListTransactions(ctx, userID, req.TransactionType, req.Page, req.Limit)
		if err != nil {
			return nil, httpkit.NewError(http.StatusInternalServerError, "unable to load transactions")
		}
		return result, nil
	}
}

func (s *Service) BalanceHandler() http.Handler {
	return httpkit.Handler("wallet.balance", auth.RequireUser()(s.makeBalanceEndpoint()), decodeEmptyRequest)
}

func (s *Service) TransactionsHandler() http.Handler {
	return httpkit.Handler("wallet.transactions", auth.RequireUser()(s.makeTransactionsEndpoint()), decodeTransactionsRequest)
}
