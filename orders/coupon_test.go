package main

import (
	"testing"
	"time"
)

func TestLookupCoupon(t *testing.T) {
	for _, code := range []string{"WELCOME10", "welcome10", "  Festive20 "} {
		if lookupCoupon(code) == nil {
			t.Errorf("lookupCoupon(%q) = nil, want a coupon", code)
		}
	}
}

func TestCouponExpired(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		code string
		want bool
	}{
		{"WELCOME10", false},
		{"FESTIVE20", false},
		{"SUMMER15", true},
	}
	for _, tt := range tests {
		if got := lookupCoupon(tt.code).expired(now); got != tt.want {
			t.Errorf("%s expired = %v, want %v", tt.code, got, tt.want)
		}
	}
}

func TestCouponDiscount(t *testing.T) {
	tests := []struct {
		name     string
		percent  int64
		subtotal int64
		want     int64
	}{
		{"exact rupees", 10, 100000, 10000},
		{"rounds down to whole rupees", 10, 89750, 8900},
		{"small order", 20, 4500, 900},
		{"under one rupee", 10, 500, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &coupon{PercentOff: tt.percent}
			if got := c.discount(tt.subtotal); got != tt.want {
				t.Fatalf("discount(%d) = %d, want %d", tt.subtotal, got, tt.want)
			}
		})
	}
}
