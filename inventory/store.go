package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Product is a sellable item. Prices are in paise (1 rupee = 100 paise).
type Product struct {
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	PricePaise int64  `json:"price_paise"`
	Stock      int64  `json:"stock"`
}

var (
	errUnknownSKU = errors.New("unknown sku")
	errOutOfStock = errors.New("out of stock")
	errBadQty     = errors.New("quantity must be positive")
)

type store struct {
	mu        sync.Mutex
	products  map[string]*Product
	warehouse warehouse
}

func newStore(products []Product, w warehouse) *store {
	s := &store{products: make(map[string]*Product, len(products)), warehouse: w}
	for _, p := range products {
		s.products[p.SKU] = &p
	}
	return s
}

// get returns a copy of the product with the given SKU.
func (s *store) get(sku string) (Product, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.products[sku]
	if !ok {
		return Product{}, errUnknownSKU
	}
	return *p, nil
}

// reserve takes qty units of sku out of stock for an order and asks the warehouse
// to hold them. It returns the stock left afterwards.
func (s *store) reserve(ctx context.Context, sku string, qty int64) (int64, error) {
	if qty <= 0 {
		return 0, errBadQty
	}

	s.mu.Lock()
	p, ok := s.products[sku]
	if !ok {
		s.mu.Unlock()
		return 0, errUnknownSKU
	}
	available := p.Stock
	s.mu.Unlock()

	if available < qty {
		return 0, errOutOfStock
	}

	// Don't hold the lock while waiting on the warehouse system.
	if err := s.warehouse.hold(ctx, sku, qty); err != nil {
		return 0, fmt.Errorf("warehouse hold: %w", err)
	}

	s.mu.Lock()
	p.Stock -= qty
	remaining := p.Stock
	s.mu.Unlock()
	return remaining, nil
}

// release puts qty units of sku back into stock, for example when payment fails.
func (s *store) release(sku string, qty int64) (int64, error) {
	if qty <= 0 {
		return 0, errBadQty
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.products[sku]
	if !ok {
		return 0, errUnknownSKU
	}
	p.Stock += qty
	return p.Stock, nil
}

// all returns a copy of every product, sorted by SKU.
func (s *store) all() []Product {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Product, 0, len(s.products))
	for _, p := range s.products {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SKU < out[j].SKU })
	return out
}
