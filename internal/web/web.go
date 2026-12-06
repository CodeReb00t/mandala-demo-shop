// Package web holds the small HTTP helpers shared by the shop services.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Env returns the environment variable key, or def if it is unset.
func Env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// Mux wraps http.ServeMux so every business route is traced and protected from panics.
type Mux struct {
	*http.ServeMux
	log *slog.Logger
}

// NewMux returns a Mux with /healthz and /readyz already registered.
func NewMux(log *slog.Logger) *Mux {
	m := &Mux{ServeMux: http.NewServeMux(), log: log}
	ok := func(w http.ResponseWriter, _ *http.Request) {
		JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
	m.ServeMux.HandleFunc("GET /healthz", ok)
	m.ServeMux.HandleFunc("GET /readyz", ok)
	return m
}

// Route registers h for pattern with a server span named after the pattern.
func (m *Mux) Route(pattern string, h http.HandlerFunc) {
	m.ServeMux.Handle(pattern, otelhttp.NewHandler(recoverPanics(m.log, h), pattern))
}

// recoverPanics turns a panic into a 500 response, an error log with the stack trace,
// and an error on the current span, instead of a dropped connection.
func recoverPanics(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			stack := string(debug.Stack())
			err := fmt.Errorf("panic: %v", v)

			span := trace.SpanFromContext(r.Context())
			span.RecordError(err, trace.WithAttributes(attribute.String("exception.stacktrace", stack)))
			span.SetStatus(codes.Error, err.Error())

			log.ErrorContext(r.Context(), "panic serving request",
				"error", err.Error(), "method", r.Method, "path", r.URL.Path, "stack", stack)
			JSON(w, http.StatusInternalServerError, ErrorBody{Error: "internal_error"})
		}()
		next.ServeHTTP(w, r)
	})
}

// Serve runs the HTTP server on addr until ctx is cancelled, then shuts down gracefully.
func Serve(ctx context.Context, log *slog.Logger, addr string, h http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", addr)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// ErrorBody is the JSON body of every error response.
type ErrorBody struct {
	Error  string `json:"error"`
	Reason string `json:"reason,omitempty"`
}

// JSON writes v as a JSON response with the given status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Decode reads a JSON request body of at most 1 MB into v.
func Decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	return json.NewDecoder(r.Body).Decode(v)
}

// NewClient returns an HTTP client that propagates trace context to other services.
func NewClient() *http.Client {
	return &http.Client{
		Transport: otelhttp.NewTransport(http.DefaultTransport,
			otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
				return r.Method + " " + r.URL.Host + r.URL.Path
			})),
		Timeout: 5 * time.Second,
	}
}

// Call sends a JSON request and decodes a JSON response into out (on 2xx) or into
// an ErrorBody (otherwise). It returns the HTTP status code.
func Call(ctx context.Context, c *http.Client, method, url string, in, out any) (int, *ErrorBody, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return 0, nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil {
			return resp.StatusCode, nil, nil
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, nil, fmt.Errorf("decode response: %w", err)
		}
		return resp.StatusCode, nil, nil
	}

	var eb ErrorBody
	if err := json.NewDecoder(resp.Body).Decode(&eb); err != nil && !errors.Is(err, io.EOF) {
		eb.Error = "unreadable_error_body"
	}
	return resp.StatusCode, &eb, nil
}
