package main

import (
	"strings"
	"time"
)

type coupon struct {
	Code       string
	PercentOff int64
	ExpiresAt  time.Time
}

var coupons = map[string]*coupon{
	"WELCOME10": {Code: "WELCOME10", PercentOff: 10, ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
	"FESTIVE20": {Code: "FESTIVE20", PercentOff: 20, ExpiresAt: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)},
	"SUMMER15":  {Code: "SUMMER15", PercentOff: 15, ExpiresAt: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)},
}

// lookupCoupon finds a coupon by code, ignoring case and surrounding spaces.
func lookupCoupon(code string) *coupon {
	return coupons[strings.ToUpper(strings.TrimSpace(code))]
}

func (c *coupon) expired(now time.Time) bool {
	return !now.Before(c.ExpiresAt)
}

// discount returns the discount on subtotal in paise, rounded down to whole rupees.
func (c *coupon) discount(subtotal int64) int64 {
	d := subtotal * c.PercentOff / 100
	return d - d%100
}
