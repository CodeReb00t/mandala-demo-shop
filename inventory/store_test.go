package main

import (
	"context"
	"errors"
	"testing"
)

func testStore() *store {
	return newStore([]Product{
		{SKU: "A", Name: "Item A", PricePaise: 10000, Stock: 5},
		{SKU: "B", Name: "Item B", PricePaise: 2500, Stock: 0},
	}, warehouse{})
}

func TestReserve(t *testing.T) {
	tests := []struct {
		name          string
		sku           string
		qty           int64
		wantRemaining int64
		wantErr       error
	}{
		{name: "takes stock", sku: "A", qty: 2, wantRemaining: 3},
		{name: "takes the last units", sku: "A", qty: 5, wantRemaining: 0},
		{name: "not enough stock", sku: "A", qty: 6, wantErr: errOutOfStock},
		{name: "sold out", sku: "B", qty: 1, wantErr: errOutOfStock},
		{name: "unknown sku", sku: "Z", qty: 1, wantErr: errUnknownSKU},
		{name: "zero qty", sku: "A", qty: 0, wantErr: errBadQty},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := testStore()
			got, err := s.reserve(context.Background(), tt.sku, tt.qty)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err == nil && got != tt.wantRemaining {
				t.Fatalf("remaining = %d, want %d", got, tt.wantRemaining)
			}
		})
	}
}

func TestReserveThenRelease(t *testing.T) {
	s := testStore()
	if _, err := s.reserve(context.Background(), "A", 4); err != nil {
		t.Fatal(err)
	}
	got, err := s.release("A", 4)
	if err != nil {
		t.Fatal(err)
	}
	if got != 5 {
		t.Fatalf("stock after release = %d, want 5", got)
	}
}

func TestGetReturnsCopy(t *testing.T) {
	s := testStore()
	p, _ := s.get("A")
	p.Stock = 999
	again, _ := s.get("A")
	if again.Stock != 5 {
		t.Fatalf("store was modified through a returned copy: stock = %d", again.Stock)
	}
}
