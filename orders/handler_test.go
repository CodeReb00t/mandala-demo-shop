package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"shop/internal/web"
)

// fakeShop serves the inventory and payments endpoints that orders calls.
type fakeShop struct {
	mu       sync.Mutex
	products map[string]product
	declined bool
	charged  []chargeRequest
}

func (f *fakeShop) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stock/{sku}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		p, ok := f.products[r.PathValue("sku")]
		if !ok {
			web.JSON(w, http.StatusNotFound, web.ErrorBody{Error: "unknown_sku"})
			return
		}
		web.JSON(w, http.StatusOK, p)
	})
	change := func(sign int64) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var req lineItem
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.mu.Lock()
			defer f.mu.Unlock()
			p := f.products[req.SKU]
			if sign < 0 && p.Stock < req.Qty {
				web.JSON(w, http.StatusConflict, web.ErrorBody{Error: "out_of_stock"})
				return
			}
			p.Stock += sign * req.Qty
			f.products[req.SKU] = p
			web.JSON(w, http.StatusOK, map[string]any{"sku": req.SKU, "remaining": p.Stock})
		}
	}
	mux.HandleFunc("POST /reserve", change(-1))
	mux.HandleFunc("POST /release", change(+1))
	mux.HandleFunc("POST /charge", func(w http.ResponseWriter, r *http.Request) {
		var req chargeRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.charged = append(f.charged, req)
		declined := f.declined
		f.mu.Unlock()
		if declined {
			web.JSON(w, http.StatusPaymentRequired, web.ErrorBody{Error: "card_declined"})
			return
		}
		web.JSON(w, http.StatusOK, map[string]string{"payment_id": "pay_test", "status": "captured"})
	})
	return mux
}

func (f *fakeShop) stock(sku string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.products[sku].Stock
}

func newTestHandler(t *testing.T, f *fakeShop) *handler {
	t.Helper()
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	return &handler{
		inventory: inventoryClient{baseURL: srv.URL, http: srv.Client()},
		payments:  paymentsClient{baseURL: srv.URL, http: srv.Client()},
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		now:       func() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) },
		store:     make(map[string]order),
	}
}

func newFakeShop() *fakeShop {
	return &fakeShop{products: map[string]product{
		"TEA": {SKU: "TEA", Name: "Tea", PricePaise: 24900, Stock: 100},
		"MUG": {SKU: "MUG", Name: "Mug", PricePaise: 39950, Stock: 1},
	}}
}

func post(t *testing.T, h *handler, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h.createOrder(rec, httptest.NewRequest(http.MethodPost, "/orders", bytes.NewReader(b)))
	return rec
}

func TestCreateOrder(t *testing.T) {
	f := newFakeShop()
	h := newTestHandler(t, f)

	rec := post(t, h, orderRequest{
		CustomerID: "cust_1",
		Items:      []lineItem{{SKU: "TEA", Qty: 2}, {SKU: "MUG", Qty: 1}},
		Coupon:     "WELCOME10",
		CardToken:  "tok_ok",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}

	var o order
	if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	// 2 x 249.00 + 399.50 = 897.50; 10% off rounded down to whole rupees = 89.00.
	if o.SubtotalPaise != 89750 || o.DiscountPaise != 8900 || o.TotalPaise != 80850 {
		t.Fatalf("subtotal/discount/total = %d/%d/%d, want 89750/8900/80850", o.SubtotalPaise, o.DiscountPaise, o.TotalPaise)
	}
	if got := f.stock("TEA"); got != 98 {
		t.Fatalf("TEA stock = %d, want 98", got)
	}
	if len(f.charged) != 1 || f.charged[0].Amount != 808.50 {
		t.Fatalf("charged = %+v, want one charge of 808.50", f.charged)
	}
}

func TestCreateOrderRejects(t *testing.T) {
	tests := []struct {
		name       string
		req        orderRequest
		wantStatus int
		wantError  string
	}{
		{
			name:       "missing card",
			req:        orderRequest{CustomerID: "c", Items: []lineItem{{SKU: "TEA", Qty: 1}}},
			wantStatus: http.StatusBadRequest, wantError: "invalid_order",
		},
		{
			name:       "qty too large",
			req:        orderRequest{CustomerID: "c", CardToken: "t", Items: []lineItem{{SKU: "TEA", Qty: 11}}},
			wantStatus: http.StatusBadRequest, wantError: "invalid_order",
		},
		{
			name:       "unknown product",
			req:        orderRequest{CustomerID: "c", CardToken: "t", Items: []lineItem{{SKU: "NOPE", Qty: 1}}},
			wantStatus: http.StatusBadRequest, wantError: "unknown_sku",
		},
		{
			name:       "not enough stock",
			req:        orderRequest{CustomerID: "c", CardToken: "t", Items: []lineItem{{SKU: "MUG", Qty: 2}}},
			wantStatus: http.StatusConflict, wantError: "out_of_stock",
		},
		{
			name:       "expired coupon",
			req:        orderRequest{CustomerID: "c", CardToken: "t", Coupon: "SUMMER15", Items: []lineItem{{SKU: "TEA", Qty: 1}}},
			wantStatus: http.StatusBadRequest, wantError: "coupon_expired",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newTestHandler(t, newFakeShop())
			rec := post(t, h, tt.req)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.wantStatus, rec.Body)
			}
			var eb web.ErrorBody
			_ = json.Unmarshal(rec.Body.Bytes(), &eb)
			if eb.Error != tt.wantError {
				t.Fatalf("error = %q, want %q", eb.Error, tt.wantError)
			}
		})
	}
}

func TestDeclinedPaymentReleasesStock(t *testing.T) {
	f := newFakeShop()
	f.declined = true
	h := newTestHandler(t, f)

	rec := post(t, h, orderRequest{CustomerID: "c", CardToken: "tok_declined", Items: []lineItem{{SKU: "TEA", Qty: 3}}})
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("status = %d, want 402", rec.Code)
	}
	if got := f.stock("TEA"); got != 100 {
		t.Fatalf("TEA stock = %d, want 100 (reservation should be released)", got)
	}
}
