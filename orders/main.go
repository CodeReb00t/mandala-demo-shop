// Command orders takes customer orders. It prices them with inventory, reserves the
// stock, applies coupons and charges the card through payments.
//
//	POST /orders        place an order
//	GET  /orders/{id}   look up an order
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/metric"

	"shop/internal/telemetry"
	"shop/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("orders stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tel, err := telemetry.Setup(ctx, "orders")
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(ctx)
	}()

	ordersCounter, err := tel.Meter.Int64Counter("orders",
		metric.WithDescription("Order attempts by outcome"))
	if err != nil {
		return err
	}

	client := web.NewClient()
	h := &handler{
		inventory: inventoryClient{baseURL: web.Env("INVENTORY_URL", "http://localhost:8083"), http: client},
		payments:  paymentsClient{baseURL: web.Env("PAYMENTS_URL", "http://localhost:8082"), http: client},
		log:       tel.Logger,
		orders:    ordersCounter,
		now:       time.Now,
		store:     make(map[string]order),
	}

	mux := web.NewMux(tel.Logger)
	mux.Route("POST /orders", h.createOrder)
	mux.Route("GET /orders/{id}", h.getOrder)

	return web.Serve(ctx, tel.Logger, web.Env("ADDR", ":8081"), mux)
}
