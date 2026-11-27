package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"wallet-service/internal/storage"
)

type mockWalletStore struct {
	updateFn func(ctx context.Context, walletID uuid.UUID, op storage.OperationType, amount int64) (int64, error)
	getFn    func(ctx context.Context, walletID uuid.UUID) (int64, error)
}

func (m *mockWalletStore) UpdateBalance(ctx context.Context, walletID uuid.UUID, op storage.OperationType, amount int64) (int64, error) {
	return m.updateFn(ctx, walletID, op, amount)
}

func (m *mockWalletStore) GetBalance(ctx context.Context, walletID uuid.UUID) (int64, error) {
	return m.getFn(ctx, walletID)
}

func newTestMux(store WalletStore) *http.ServeMux {
	mux := http.NewServeMux()
	h := NewWalletHandler(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.RegisterRoutes(mux)
	return mux
}

func TestUpdateWalletHandler(t *testing.T) {
	validID := uuid.New()

	tests := []struct {
		name       string
		body       string
		mockUpdate func(ctx context.Context, walletID uuid.UUID, op storage.OperationType, amount int64) (int64, error)
		wantStatus int
		wantBal    int64
	}{
		{
			name: "valid deposit",
			body: `{"valletId":"` + validID.String() + `","operationType":"DEPOSIT","amount":1000}`,
			mockUpdate: func(_ context.Context, walletID uuid.UUID, op storage.OperationType, amount int64) (int64, error) {
				if walletID != validID || op != storage.OperationDeposit || amount != 1000 {
					t.Fatalf("unexpected args: %v %v %d", walletID, op, amount)
				}
				return 1000, nil
			},
			wantStatus: http.StatusOK,
			wantBal:    1000,
		},
		{
			name: "valid withdraw",
			body: `{"valletId":"` + validID.String() + `","operationType":"WITHDRAW","amount":250}`,
			mockUpdate: func(_ context.Context, _ uuid.UUID, _ storage.OperationType, _ int64) (int64, error) {
				return 750, nil
			},
			wantStatus: http.StatusOK,
			wantBal:    750,
		},
		{
			name:       "invalid uuid",
			body:       `{"valletId":"not-a-uuid","operationType":"DEPOSIT","amount":100}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid operationType",
			body:       `{"valletId":"` + validID.String() + `","operationType":"TRANSFER","amount":100}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "zero amount",
			body:       `{"valletId":"` + validID.String() + `","operationType":"DEPOSIT","amount":0}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "negative amount",
			body:       `{"valletId":"` + validID.String() + `","operationType":"DEPOSIT","amount":-50}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid json",
			body:       `{invalid`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "unknown field rejected",
			// Поле "walletId" вместо требуемого "valletId" должно отклоняться с 400 Bad Request.
			body:       `{"walletId":"` + validID.String() + `","operationType":"DEPOSIT","amount":100}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "insufficient funds",
			body: `{"valletId":"` + validID.String() + `","operationType":"WITHDRAW","amount":5000}`,
			mockUpdate: func(_ context.Context, _ uuid.UUID, _ storage.OperationType, _ int64) (int64, error) {
				return 0, storage.ErrInsufficientFunds
			},
			wantStatus: http.StatusConflict,
		},
		{
			name: "wallet not found on withdraw",
			body: `{"valletId":"` + validID.String() + `","operationType":"WITHDRAW","amount":100}`,
			mockUpdate: func(_ context.Context, _ uuid.UUID, _ storage.OperationType, _ int64) (int64, error) {
				return 0, storage.ErrWalletNotFound
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "unexpected storage error",
			body: `{"valletId":"` + validID.String() + `","operationType":"DEPOSIT","amount":100}`,
			mockUpdate: func(_ context.Context, _ uuid.UUID, _ storage.OperationType, _ int64) (int64, error) {
				return 0, errors.New("db connection lost")
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mux := newTestMux(&mockWalletStore{updateFn: tc.mockUpdate})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/wallet", bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}

			if tc.wantStatus == http.StatusOK {
				var resp walletResponse
				if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if resp.Balance != tc.wantBal || resp.WalletID != validID.String() {
					t.Fatalf("unexpected response: %+v", resp)
				}
			}
		})
	}
}

func TestGetWalletHandler(t *testing.T) {
	validID := uuid.New()

	tests := []struct {
		name       string
		path       string
		mockGet    func(ctx context.Context, walletID uuid.UUID) (int64, error)
		wantStatus int
		wantBal    int64
	}{
		{
			name: "existing wallet",
			path: "/api/v1/wallets/" + validID.String(),
			mockGet: func(_ context.Context, walletID uuid.UUID) (int64, error) {
				if walletID != validID {
					t.Fatalf("unexpected walletID: %v", walletID)
				}
				return 4200, nil
			},
			wantStatus: http.StatusOK,
			wantBal:    4200,
		},
		{
			name:       "invalid uuid",
			path:       "/api/v1/wallets/bad-uuid",
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "wallet not found",
			path: "/api/v1/wallets/" + validID.String(),
			mockGet: func(_ context.Context, _ uuid.UUID) (int64, error) {
				return 0, storage.ErrWalletNotFound
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "internal error",
			path: "/api/v1/wallets/" + validID.String(),
			mockGet: func(_ context.Context, _ uuid.UUID) (int64, error) {
				return 0, errors.New("unexpected error")
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mux := newTestMux(&mockWalletStore{getFn: tc.mockGet})
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}

			if tc.wantStatus == http.StatusOK {
				var resp walletResponse
				if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if resp.Balance != tc.wantBal || resp.WalletID != validID.String() {
					t.Fatalf("unexpected response: %+v", resp)
				}
			}
		})
	}
}
