package main

import (
	"errors"
	"testing"
)

func TestValidate(t *testing.T) {
	items := []chargeItem{
		{SKU: "TEA", Qty: 2, UnitPricePaise: 24900},
		{SKU: "MUG", Qty: 1, UnitPricePaise: 39950},
	} // 897.50 rupees

	tests := []struct {
		name      string
		req       chargeRequest
		wantPaise int64
		wantErr   error
	}{
		{
			name:      "amount equals items",
			req:       chargeRequest{OrderID: "o1", Amount: 897.50, Currency: "INR", Items: items, CardToken: "tok"},
			wantPaise: 89750,
		},
		{
			name:      "amount equals items minus discount",
			req:       chargeRequest{OrderID: "o1", Amount: 797.50, Currency: "INR", Items: items, DiscountPaise: 10000, CardToken: "tok"},
			wantPaise: 79750,
		},
		{
			name:    "amount too low",
			req:     chargeRequest{OrderID: "o1", Amount: 500, Currency: "INR", Items: items, CardToken: "tok"},
			wantErr: errAmountMismatch,
		},
		{
			name:    "wrong currency",
			req:     chargeRequest{OrderID: "o1", Amount: 897.50, Currency: "USD", Items: items, CardToken: "tok"},
			wantErr: errCurrency,
		},
		{
			name:    "no items",
			req:     chargeRequest{OrderID: "o1", Amount: 10, Currency: "INR", CardToken: "tok"},
			wantErr: errInvalid,
		},
		{
			name:    "missing card",
			req:     chargeRequest{OrderID: "o1", Amount: 897.50, Currency: "INR", Items: items},
			wantErr: errInvalid,
		},
		{
			name:    "discount larger than items",
			req:     chargeRequest{OrderID: "o1", Amount: 1, Currency: "INR", Items: items, DiscountPaise: 100000, CardToken: "tok"},
			wantErr: errInvalid,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validate(tt.req)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && got != tt.wantPaise {
				t.Fatalf("amount = %d paise, want %d", got, tt.wantPaise)
			}
		})
	}
}
