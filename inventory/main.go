// Command inventory tracks product prices and stock.
//
//	GET  /stock/{sku}   product price and current stock
//	POST /reserve       {"sku": "...", "qty": 1}  take stock for an order
//	POST /release       {"sku": "...", "qty": 1}  give stock back
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"shop/internal/telemetry"
	"shop/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("inventory stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tel, err := telemetry.Setup(ctx, "inventory")
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(ctx)
	}()

	s := newStore(catalog(), warehouse{tracer: tel.Tracer, minLatency: 10 * time.Millisecond, maxLatency: 30 * time.Millisecond})

	_, err = tel.Meter.Int64ObservableGauge("inventory_stock",
		metric.WithDescription("Units in stock per SKU"),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			for _, p := range s.all() {
				o.Observe(p.Stock, metric.WithAttributes(attribute.String("sku", p.SKU)))
			}
			return nil
		}))
	if err != nil {
		return err
	}

	h := &handler{store: s, log: tel.Logger}
	mux := web.NewMux(tel.Logger)
	mux.Route("GET /stock/{sku}", h.getStock)
	mux.Route("POST /reserve", h.reserve)
	mux.Route("POST /release", h.release)

	return web.Serve(ctx, tel.Logger, web.Env("ADDR", ":8083"), mux)
}

type handler struct {
	store *store
	log   *slog.Logger
}

type stockChange struct {
	SKU string `json:"sku"`
	Qty int64  `json:"qty"`
}

type stockResult struct {
	SKU       string `json:"sku"`
	Remaining int64  `json:"remaining"`
}

func (h *handler) getStock(w http.ResponseWriter, r *http.Request) {
	p, err := h.store.get(r.PathValue("sku"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	web.JSON(w, http.StatusOK, p)
}

func (h *handler) reserve(w http.ResponseWriter, r *http.Request) {
	var req stockChange
	if err := web.Decode(w, r, &req); err != nil {
		web.JSON(w, http.StatusBadRequest, web.ErrorBody{Error: "invalid_json"})
		return
	}
	remaining, err := h.store.reserve(r.Context(), req.SKU, req.Qty)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.log.InfoContext(r.Context(), "stock reserved", "sku", req.SKU, "qty", req.Qty, "remaining", remaining)
	web.JSON(w, http.StatusOK, stockResult{SKU: req.SKU, Remaining: remaining})
}

func (h *handler) release(w http.ResponseWriter, r *http.Request) {
	var req stockChange
	if err := web.Decode(w, r, &req); err != nil {
		web.JSON(w, http.StatusBadRequest, web.ErrorBody{Error: "invalid_json"})
		return
	}
	remaining, err := h.store.release(req.SKU, req.Qty)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	h.log.InfoContext(r.Context(), "stock released", "sku", req.SKU, "qty", req.Qty, "remaining", remaining)
	web.JSON(w, http.StatusOK, stockResult{SKU: req.SKU, Remaining: remaining})
}

func (h *handler) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errUnknownSKU):
		web.JSON(w, http.StatusNotFound, web.ErrorBody{Error: "unknown_sku"})
	case errors.Is(err, errOutOfStock):
		web.JSON(w, http.StatusConflict, web.ErrorBody{Error: "out_of_stock"})
	case errors.Is(err, errBadQty):
		web.JSON(w, http.StatusBadRequest, web.ErrorBody{Error: "invalid_qty"})
	default:
		h.log.ErrorContext(r.Context(), "inventory request failed", "error", err.Error())
		web.JSON(w, http.StatusInternalServerError, web.ErrorBody{Error: "internal_error"})
	}
}
