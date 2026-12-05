// Command payments is a fake payment processor.
//
//	POST /charge   charge a card for an order
//
// The card token "tok_declined" is always declined; every other token is captured.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"shop/internal/telemetry"
	"shop/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("payments stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tel, err := telemetry.Setup(ctx, "payments")
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(ctx)
	}()

	charges, err := tel.Meter.Int64Counter("charges",
		metric.WithDescription("Charge attempts by result: captured, declined or rejected"))
	if err != nil {
		return err
	}

	h := &handler{log: tel.Logger, tracer: tel.Tracer, charges: charges}
	mux := web.NewMux(tel.Logger)
	mux.Route("POST /charge", h.charge)

	return web.Serve(ctx, tel.Logger, web.Env("ADDR", ":8082"), mux)
}

type handler struct {
	log     *slog.Logger
	tracer  trace.Tracer
	charges metric.Int64Counter
}

func (h *handler) charge(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req chargeRequest
	if err := web.Decode(w, r, &req); err != nil {
		h.count(ctx, "rejected", "invalid_json")
		web.JSON(w, http.StatusBadRequest, web.ErrorBody{Error: "invalid_json"})
		return
	}

	amountPaise, err := validate(req)
	if err != nil {
		h.count(ctx, "rejected", err.Error())
		status := http.StatusBadRequest
		if errors.Is(err, errAmountMismatch) {
			status = http.StatusUnprocessableEntity
		}
		h.log.WarnContext(ctx, "charge rejected",
			"order_id", req.OrderID, "reason", err.Error(), "amount", req.Amount,
			"items", len(req.Items), "discount_paise", req.DiscountPaise)
		web.JSON(w, status, web.ErrorBody{Error: err.Error()})
		return
	}

	if err := h.authorize(ctx, req.CardToken); err != nil {
		h.count(ctx, "declined", "card_declined")
		h.log.InfoContext(ctx, "charge declined", "order_id", req.OrderID, "amount_paise", amountPaise)
		web.JSON(w, http.StatusPaymentRequired, web.ErrorBody{Error: "card_declined"})
		return
	}

	h.count(ctx, "captured", "")
	resp := chargeResponse{PaymentID: "pay_" + randomHex(8), Status: "captured", AmountPaise: amountPaise}
	h.log.InfoContext(ctx, "charge captured", "order_id", req.OrderID, "payment_id", resp.PaymentID, "amount_paise", amountPaise)
	web.JSON(w, http.StatusOK, resp)
}

var errDeclined = errors.New("card declined")

// authorize simulates the card network: a short delay, then approve or decline.
func (h *handler) authorize(ctx context.Context, token string) error {
	_, span := h.tracer.Start(ctx, "card_network.authorize", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	select {
	case <-time.After(20*time.Millisecond + mrand.N(40*time.Millisecond)):
	case <-ctx.Done():
		return ctx.Err()
	}
	if token == "tok_declined" {
		span.SetAttributes(attribute.Bool("declined", true))
		return errDeclined
	}
	return nil
}

func (h *handler) count(ctx context.Context, result, reason string) {
	attrs := []attribute.KeyValue{attribute.String("result", result)}
	if reason != "" {
		attrs = append(attrs, attribute.String("reason", reason))
	}
	h.charges.Add(ctx, 1, metric.WithAttributes(attrs...))
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
