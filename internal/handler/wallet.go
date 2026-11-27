package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"wallet-service/internal/storage"
)

type WalletStore interface {
	UpdateBalance(ctx context.Context, walletID uuid.UUID, op storage.OperationType, amount int64) (int64, error)
	GetBalance(ctx context.Context, walletID uuid.UUID) (int64, error)
}

type WalletHandler struct {
	store  WalletStore
	logger *slog.Logger
}

func NewWalletHandler(store WalletStore, logger *slog.Logger) *WalletHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &WalletHandler{
		store:  store,
		logger: logger,
	}
}

func (h *WalletHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/wallet", h.UpdateWallet)
	mux.HandleFunc("GET /api/v1/wallets/{id}", h.GetWallet)
}

type updateWalletRequest struct {
	WalletID      string                `json:"valletId"`
	OperationType storage.OperationType `json:"operationType"`
	Amount        int64                 `json:"amount"`
}

type walletResponse struct {
	WalletID string `json:"walletId"`
	Balance  int64  `json:"balance"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func (h *WalletHandler) UpdateWallet(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req updateWalletRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid request body"})
		return
	}

	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request body must contain a single JSON object"})
		return
	}

	walletID, err := uuid.Parse(req.WalletID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid valletId: must be a valid UUID"})
		return
	}

	if req.OperationType != storage.OperationDeposit && req.OperationType != storage.OperationWithdraw {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid operationType: must be DEPOSIT or WITHDRAW"})
		return
	}

	if req.Amount <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "amount must be greater than 0"})
		return
	}

	balance, err := h.store.UpdateBalance(r.Context(), walletID, req.OperationType, req.Amount)
	if err != nil {
		h.handleStorageError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, walletResponse{
		WalletID: walletID.String(),
		Balance:  balance,
	})
}

func (h *WalletHandler) GetWallet(w http.ResponseWriter, r *http.Request) {
	walletID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid wallet UUID"})
		return
	}

	balance, err := h.store.GetBalance(r.Context(), walletID)
	if err != nil {
		h.handleStorageError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, walletResponse{
		WalletID: walletID.String(),
		Balance:  balance,
	})
}

func (h *WalletHandler) handleStorageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrInvalidAmount), errors.Is(err, storage.ErrInvalidOperation):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
	case errors.Is(err, storage.ErrWalletNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: err.Error()})
	case errors.Is(err, storage.ErrInsufficientFunds), errors.Is(err, storage.ErrBalanceOverflow):
		writeJSON(w, http.StatusConflict, errorResponse{Error: err.Error()})
	default:
		h.logger.Error("storage error", slog.Any("error", err))
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "internal server error"})
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
