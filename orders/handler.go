package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"shop/internal/web"
)

type orderRequest struct {
	CustomerID string     `json:"customer_id"`
	Items      []lineItem `json:"items"`
	Coupon     string     `json:"coupon,omitempty"`
	CardToken  string     `json:"card_token"`
}

type lineItem struct {
	SKU string `json:"sku"`
	Qty int64  `json:"qty"`
}

type orderLine struct {
	SKU            string `json:"sku"`
	Name           string `json:"name"`
	Qty            int64  `json:"qty"`
	UnitPricePaise int64  `json:"unit_price_paise"`
}

type order struct {
	ID            string      `json:"id"`
	CustomerID    string      `json:"customer_id"`
	Lines         []orderLine `json:"lines"`
	Coupon        string      `json:"coupon,omitempty"`
	SubtotalPaise int64       `json:"subtotal_paise"`
	DiscountPaise int64       `json:"discount_paise"`
	TotalPaise    int64       `json:"total_paise"`
	PaymentID     string      `json:"payment_id"`
	Status        string      `json:"status"`
	CreatedAt     time.Time   `json:"created_at"`
}

const maxQtyPerLine = 10

type handler struct {
	inventory inventoryClient
	payments  paymentsClient
	log       *slog.Logger
	orders    metric.Int64Counter
	now       func() time.Time

	mu    sync.RWMutex
	store map[string]order
}

func (h *handler) createOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req orderRequest
	if err := web.Decode(w, r, &req); err != nil {
		h.fail(ctx, w, http.StatusBadRequest, "invalid", web.ErrorBody{Error: "invalid_json"})
		return
	}
	if reason := validateOrder(req); reason != "" {
		h.fail(ctx, w, http.StatusBadRequest, "invalid", web.ErrorBody{Error: "invalid_order", Reason: reason})
		return
	}

	o := order{ID: "ord_" + randomHex(8), CustomerID: req.CustomerID, CreatedAt: h.now().UTC()}

	// Price every line and check there is enough stock.
	for _, it := range req.Items {
		p, err := h.inventory.product(ctx, it.SKU)
		if errors.Is(err, errUnknownSKU) {
			h.fail(ctx, w, http.StatusBadRequest, "invalid", web.ErrorBody{Error: "unknown_sku", Reason: it.SKU})
			return
		}
		if err != nil {
			h.upstreamFail(ctx, w, err)
			return
		}
		if p.Stock < it.Qty {
			h.fail(ctx, w, http.StatusConflict, "out_of_stock", web.ErrorBody{Error: "out_of_stock", Reason: it.SKU})
			return
		}
		o.Lines = append(o.Lines, orderLine{SKU: p.SKU, Name: p.Name, Qty: it.Qty, UnitPricePaise: p.PricePaise})
		o.SubtotalPaise += p.PricePaise * it.Qty
	}

	if req.Coupon != "" {
		c := lookupCoupon(req.Coupon)
		if c.expired(h.now()) {
			h.fail(ctx, w, http.StatusBadRequest, "invalid", web.ErrorBody{Error: "coupon_expired"})
			return
		}
		o.Coupon = c.Code
		o.DiscountPaise = c.discount(o.SubtotalPaise)
	}
	o.TotalPaise = o.SubtotalPaise - o.DiscountPaise

	// Reserve stock. If any line fails, give back what was already reserved.
	var reserved []orderLine
	for _, l := range o.Lines {
		if err := h.inventory.reserve(ctx, l.SKU, l.Qty); err != nil {
			h.releaseAll(ctx, reserved)
			if errors.Is(err, errOutOfStock) {
				h.fail(ctx, w, http.StatusConflict, "out_of_stock", web.ErrorBody{Error: "out_of_stock", Reason: l.SKU})
				return
			}
			h.upstreamFail(ctx, w, err)
			return
		}
		reserved = append(reserved, l)
	}

	paymentID, err := h.payments.charge(ctx, chargeRequestFor(o, req.CardToken))
	if err != nil {
		h.releaseAll(ctx, reserved)
		var pe *paymentError
		if errors.As(err, &pe) {
			h.log.WarnContext(ctx, "payment failed", "order_id", o.ID, "reason", pe.Reason, "total_paise", o.TotalPaise)
			h.fail(ctx, w, http.StatusPaymentRequired, "payment_failed", web.ErrorBody{Error: "payment_failed", Reason: pe.Reason})
			return
		}
		h.upstreamFail(ctx, w, err)
		return
	}

	o.PaymentID = paymentID
	o.Status = "confirmed"
	h.mu.Lock()
	h.store[o.ID] = o
	h.mu.Unlock()

	h.count(ctx, "created")
	h.log.InfoContext(ctx, "order created", "order_id", o.ID, "total_paise", o.TotalPaise, "lines", len(o.Lines))
	web.JSON(w, http.StatusCreated, o)
}

func (h *handler) getOrder(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	o, ok := h.store[r.PathValue("id")]
	h.mu.RUnlock()
	if !ok {
		web.JSON(w, http.StatusNotFound, web.ErrorBody{Error: "not_found"})
		return
	}
	web.JSON(w, http.StatusOK, o)
}

func validateOrder(req orderRequest) string {
	switch {
	case req.CustomerID == "":
		return "customer_id is required"
	case req.CardToken == "":
		return "card_token is required"
	case len(req.Items) == 0:
		return "at least one item is required"
	}
	for _, it := range req.Items {
		if it.SKU == "" || it.Qty < 1 || it.Qty > maxQtyPerLine {
			return "each item needs a sku and a qty from 1 to 10"
		}
	}
	return ""
}

func chargeRequestFor(o order, cardToken string) chargeRequest {
	items := make([]chargeItem, len(o.Lines))
	for i, l := range o.Lines {
		items[i] = chargeItem{SKU: l.SKU, Qty: l.Qty, UnitPricePaise: l.UnitPricePaise}
	}
	return chargeRequest{
		OrderID:       o.ID,
		Amount:        float64(o.TotalPaise) / 100,
		Currency:      "INR",
		Items:         items,
		DiscountPaise: o.DiscountPaise,
		CardToken:     cardToken,
	}
}

func (h *handler) releaseAll(ctx context.Context, lines []orderLine) {
	for _, l := range lines {
		if err := h.inventory.release(ctx, l.SKU, l.Qty); err != nil {
			h.log.ErrorContext(ctx, "release stock failed", "sku", l.SKU, "qty", l.Qty, "error", err.Error())
		}
	}
}

func (h *handler) fail(ctx context.Context, w http.ResponseWriter, status int, outcome string, body web.ErrorBody) {
	h.count(ctx, outcome)
	web.JSON(w, status, body)
}

func (h *handler) upstreamFail(ctx context.Context, w http.ResponseWriter, err error) {
	h.log.ErrorContext(ctx, "upstream call failed", "error", err.Error())
	h.fail(ctx, w, http.StatusBadGateway, "error", web.ErrorBody{Error: "upstream_error"})
}

func (h *handler) count(ctx context.Context, status string) {
	if h.orders != nil {
		h.orders.Add(ctx, 1, metric.WithAttributes(attribute.String("status", status)))
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
