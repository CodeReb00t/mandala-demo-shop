package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"shop/internal/web"
)

var (
	errUnknownSKU = errors.New("unknown sku")
	errOutOfStock = errors.New("out of stock")
)

// paymentError means payments refused the charge; Reason is its error code.
type paymentError struct{ Reason string }

func (e *paymentError) Error() string { return "payment failed: " + e.Reason }

type product struct {
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	PricePaise int64  `json:"price_paise"`
	Stock      int64  `json:"stock"`
}

type inventoryClient struct {
	baseURL string
	http    *http.Client
}

func (c inventoryClient) product(ctx context.Context, sku string) (product, error) {
	var p product
	status, eb, err := web.Call(ctx, c.http, http.MethodGet, c.baseURL+"/stock/"+url.PathEscape(sku), nil, &p)
	switch {
	case err != nil:
		return product{}, fmt.Errorf("inventory: %w", err)
	case status == http.StatusNotFound:
		return product{}, errUnknownSKU
	case eb != nil:
		return product{}, fmt.Errorf("inventory: status %d: %s", status, eb.Error)
	}
	return p, nil
}

func (c inventoryClient) reserve(ctx context.Context, sku string, qty int64) error {
	return c.change(ctx, "/reserve", sku, qty)
}

func (c inventoryClient) release(ctx context.Context, sku string, qty int64) error {
	return c.change(ctx, "/release", sku, qty)
}

func (c inventoryClient) change(ctx context.Context, path, sku string, qty int64) error {
	body := map[string]any{"sku": sku, "qty": qty}
	status, eb, err := web.Call(ctx, c.http, http.MethodPost, c.baseURL+path, body, nil)
	switch {
	case err != nil:
		return fmt.Errorf("inventory: %w", err)
	case status == http.StatusConflict:
		return errOutOfStock
	case status == http.StatusNotFound:
		return errUnknownSKU
	case eb != nil:
		return fmt.Errorf("inventory: status %d: %s", status, eb.Error)
	}
	return nil
}

type chargeRequest struct {
	OrderID       string       `json:"order_id"`
	Amount        float64      `json:"amount"` // rupees
	Currency      string       `json:"currency"`
	Items         []chargeItem `json:"items"`
	DiscountPaise int64        `json:"discount_paise"`
	CardToken     string       `json:"card_token"`
}

type chargeItem struct {
	SKU            string `json:"sku"`
	Qty            int64  `json:"qty"`
	UnitPricePaise int64  `json:"unit_price_paise"`
}

type paymentsClient struct {
	baseURL string
	http    *http.Client
}

func (c paymentsClient) charge(ctx context.Context, req chargeRequest) (string, error) {
	var resp struct {
		PaymentID string `json:"payment_id"`
	}
	status, eb, err := web.Call(ctx, c.http, http.MethodPost, c.baseURL+"/charge", req, &resp)
	switch {
	case err != nil:
		return "", fmt.Errorf("payments: %w", err)
	case status == http.StatusPaymentRequired, status == http.StatusUnprocessableEntity, status == http.StatusBadRequest:
		return "", &paymentError{Reason: eb.Error}
	case eb != nil:
		return "", fmt.Errorf("payments: status %d: %s", status, eb.Error)
	}
	return resp.PaymentID, nil
}
