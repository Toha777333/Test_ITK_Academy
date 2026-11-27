package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"wallet-service/internal/config"
	"wallet-service/internal/handler"
	"wallet-service/internal/storage"
)

func setupTestServer(t *testing.T) (*httptest.Server, *storage.Storage) {
	t.Helper()

	if os.Getenv("CONFIG_PATH") == "" {
		t.Setenv("CONFIG_PATH", filepath.Join("..", "config.env"))
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	cfg.DBQueryTimeout = 15 * time.Second

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	store, err := storage.New(ctx, cfg)
	if err != nil {
		if os.Getenv("REQUIRE_INTEGRATION_TESTS") == "1" {
			t.Fatalf("connect to postgres: %v", err)
		}
		t.Skipf("skipping integration test: postgres is unavailable (%v)", err)
	}
	t.Cleanup(store.Close)

	migCtx, migCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer migCancel()
	if err := store.RunMigrations(migCtx); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	mux := http.NewServeMux()
	h := handler.NewWalletHandler(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	h.RegisterRoutes(mux)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, store
}

type walletResp struct {
	WalletID string `json:"walletId"`
	Balance  int64  `json:"balance"`
}

func postWallet(t *testing.T, client *http.Client, baseURL, walletID, op string, amount int64) (int, walletResp) {
	t.Helper()
	payload := fmt.Sprintf(`{"valletId":%q,"operationType":%q,"amount":%d}`, walletID, op, amount)
	resp, err := client.Post(baseURL+"/api/v1/wallet", "application/json", bytes.NewBufferString(payload))
	if err != nil {
		t.Fatalf("POST /api/v1/wallet error: %v", err)
	}
	defer resp.Body.Close()

	var body walletResp
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func getWallet(t *testing.T, client *http.Client, baseURL, walletID string) (int, walletResp) {
	t.Helper()
	resp, err := client.Get(baseURL + "/api/v1/wallets/" + walletID)
	if err != nil {
		t.Fatalf("GET /api/v1/wallets error: %v", err)
	}
	defer resp.Body.Close()

	var body walletResp
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func TestWalletLifecycleIntegration(t *testing.T) {
	srv, _ := setupTestServer(t)
	client := srv.Client()
	walletID := uuid.New().String()

	code, _ := getWallet(t, client, srv.URL, walletID)
	if code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing wallet, got %d", code)
	}

	code, body := postWallet(t, client, srv.URL, walletID, "DEPOSIT", 1000)
	if code != http.StatusOK || body.Balance != 1000 {
		t.Fatalf("deposit failed: status=%d body=%+v", code, body)
	}

	code, body = postWallet(t, client, srv.URL, walletID, "WITHDRAW", 400)
	if code != http.StatusOK || body.Balance != 600 {
		t.Fatalf("withdraw failed: status=%d body=%+v", code, body)
	}

	code, _ = postWallet(t, client, srv.URL, walletID, "WITHDRAW", 700)
	if code != http.StatusConflict {
		t.Fatalf("expected 409 for overdraft, got %d", code)
	}

	code, body = getWallet(t, client, srv.URL, walletID)
	if code != http.StatusOK || body.Balance != 600 {
		t.Fatalf("unexpected final balance: status=%d body=%+v", code, body)
	}
}

func TestWalletConcurrency1000RequestsSameWallet(t *testing.T) {
	srv, _ := setupTestServer(t)

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConns = 200
	transport.MaxIdleConnsPerHost = 200
	client := &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
	}

	t.Run("1000 concurrent deposits", func(t *testing.T) {
		walletID := uuid.New().String()
		const totalRequests = 1000
		const depositAmount int64 = 10

		var (
			wg       sync.WaitGroup
			okCount  atomic.Int64 // Счётчик успешных 200 OK.
			err5xx   atomic.Int64 // Счётчик серверных ошибок >= 500 (должен остаться 0).
			otherErr atomic.Int64 // Счётчик сетевых/неожиданных ошибок (должен остаться 0).
			sem      = make(chan struct{}, 100)
		)

		for i := 0; i < totalRequests; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				payload := fmt.Sprintf(`{"valletId":%q,"operationType":"DEPOSIT","amount":%d}`, walletID, depositAmount)
				resp, err := client.Post(srv.URL+"/api/v1/wallet", "application/json", bytes.NewBufferString(payload))
				if err != nil {
					otherErr.Add(1)
					return
				}

				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()

				if resp.StatusCode == http.StatusOK {
					okCount.Add(1)
				} else if resp.StatusCode >= 500 {
					err5xx.Add(1)
				} else {
					otherErr.Add(1)
				}
			}()
		}
		wg.Wait()

		if err5xx.Load() > 0 || otherErr.Load() > 0 {
			t.Fatalf("unexpected failures: 5xx=%d other=%d ok=%d", err5xx.Load(), otherErr.Load(), okCount.Load())
		}
		if okCount.Load() != totalRequests {
			t.Fatalf("expected %d OK responses, got %d", totalRequests, okCount.Load())
		}

		code, body := getWallet(t, client, srv.URL, walletID)
		if code != http.StatusOK || body.Balance != totalRequests*depositAmount {
			t.Fatalf("expected balance %d, got status=%d balance=%d", totalRequests*depositAmount, code, body.Balance)
		}
	})

	t.Run("1000 concurrent withdraws without negative balance", func(t *testing.T) {
		walletID := uuid.New().String()
		code, _ := postWallet(t, client, srv.URL, walletID, "DEPOSIT", 500)
		if code != http.StatusOK {
			t.Fatalf("seed deposit failed: status=%d", code)
		}

		const totalRequests = 1000
		const withdrawAmount int64 = 10

		var (
			wg          sync.WaitGroup
			okCount     atomic.Int64 // Успешные списания (ожидается 50).
			conflictCnt atomic.Int64 // Отказы 409 Conflict из-за нехватки средств (ожидается 950).
			err5xx      atomic.Int64 // Серверные ошибки 50x (ожидается 0).
			unexpected  atomic.Int64 // Любые прочие непредвиденные ошибки (ожидается 0).
			sem         = make(chan struct{}, 100)
		)

		for i := 0; i < totalRequests; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				payload := fmt.Sprintf(`{"valletId":%q,"operationType":"WITHDRAW","amount":%d}`, walletID, withdrawAmount)
				resp, err := client.Post(srv.URL+"/api/v1/wallet", "application/json", bytes.NewBufferString(payload))
				if err != nil {
					unexpected.Add(1)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()

				switch {
				case resp.StatusCode == http.StatusOK:
					okCount.Add(1)
				case resp.StatusCode == http.StatusConflict:
					conflictCnt.Add(1)
				case resp.StatusCode >= 500:
					err5xx.Add(1)
				default:
					unexpected.Add(1)
				}
			}()
		}
		wg.Wait()

		if err5xx.Load() > 0 || unexpected.Load() > 0 {
			t.Fatalf("unexpected errors: 5xx=%d unexpected=%d", err5xx.Load(), unexpected.Load())
		}
		if okCount.Load() != 50 || conflictCnt.Load() != 950 {
			t.Fatalf("expected 50 OK and 950 409 Conflict, got ok=%d conflict=%d", okCount.Load(), conflictCnt.Load())
		}

		code, body := getWallet(t, client, srv.URL, walletID)
		if code != http.StatusOK || body.Balance != 0 {
			t.Fatalf("expected final balance 0, got status=%d balance=%d", code, body.Balance)
		}
	})
}
