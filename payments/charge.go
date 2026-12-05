package main

import "errors"

// chargeRequest is the body of POST /charge.
type chargeRequest struct {
	OrderID string `json:"order_id"`
	// Amount is the total to charge, in rupees. It is the original v1 API field and
	// is kept so older clients keep working.
	Amount        float64      `json:"amount"`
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

type chargeResponse struct {
	PaymentID   string `json:"payment_id"`
	Status      string `json:"status"`
	AmountPaise int64  `json:"amount_paise"`
}

var (
	errInvalid        = errors.New("invalid_request")
	errCurrency       = errors.New("unsupported_currency")
	errAmountMismatch = errors.New("amount_mismatch")
)

// validate checks that a charge is well formed and that the amount equals the sum of
// its line items minus the discount. It returns the amount in paise.
func validate(req chargeRequest) (int64, error) {
	if req.OrderID == "" || req.CardToken == "" || len(req.Items) == 0 {
		return 0, errInvalid
	}
	if req.Currency != "INR" {
		return 0, errCurrency
	}

	var itemsTotal int64
	for _, it := range req.Items {
		if it.Qty <= 0 || it.UnitPricePaise < 0 {
			return 0, errInvalid
		}
		itemsTotal += it.UnitPricePaise * it.Qty
	}
	if req.DiscountPaise < 0 || req.DiscountPaise > itemsTotal {
		return 0, errInvalid
	}

	amountPaise := int64(req.Amount * 100)
	if amountPaise <= 0 {
		return 0, errInvalid
	}
	if amountPaise != itemsTotal-req.DiscountPaise {
		return 0, errAmountMismatch
	}
	return amountPaise, nil
}
