package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
)

type logger interface {
	Debug(msg string, kv ...any)
	Info(msg string, kv ...any)
	Warn(msg string, kv ...any)
	Error(msg string, err error, kv ...any)
	With(component string) logger
}

const (
	addr        = "127.0.0.1:8080"
	paymentsURL = "http://127.0.0.1:1/v1/charges?token=sk_live_51HqT9xExampleKey"
	bearer      = "Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJvcmRlcnMifQ.c2lnbmF0dXJl"
	databaseURL = "postgres://app:s3cr3t-pw@db.internal:5432/orders"
)

type metrics struct{ pending []string }

func (m *metrics) flush() int { return len(m.pending) }

func run(l logger, m *metrics) error {
	app, db := l.With("app"), l.With("db")
	app.Info("starting service", "service", "orders", "version", "1.4.2")
	app.Debug("config loaded", "env", "production", "port", 8080, "log_level", "debug")
	db.Info("connecting to database", "url", databaseURL)
	db.Info("database connected", "pool_size", 10)
	db.Debug("migrations up to date", "version", 17)

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	httpLog := l.With("http")
	srv := &http.Server{Handler: accessLog(httpLog, routes(l))}
	go srv.Serve(ln)
	httpLog.Info("listening", "port", 8080)

	requests := []struct{ method, path string }{
		{http.MethodGet, "/healthz"},
		{http.MethodPost, "/login"},
		{http.MethodPost, "/orders"},
		{http.MethodGet, "/orders/42"},
		{http.MethodGet, "/orders/999"},
		{http.MethodPost, "/orders/42/pay"},
		{http.MethodGet, "/orders"},
	}
	for _, r := range requests {
		if err := send(r.method, "http://"+addr+r.path); err != nil {
			return err
		}
	}

	app.Info("shutting down")
	if err := srv.Shutdown(context.Background()); err != nil {
		return err
	}
	app.Info("metrics flushed", "pending", m.flush())
	app.Info("server stopped")
	return nil
}

func routes(l logger) http.Handler {
	auth, orders, pay := l.With("auth"), l.With("orders"), l.With("payments")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("POST /login", func(http.ResponseWriter, *http.Request) {
		auth.Info("user signed in", "email", "alice@example.com")
	})
	mux.HandleFunc("POST /orders", func(w http.ResponseWriter, _ *http.Request) {
		orders.Info("order created", "order_id", 42)
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /orders", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		if id := r.PathValue("id"); id != "42" {
			orders.Debug("order not found", "order_id", id)
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("POST /orders/{id}/pay", func(w http.ResponseWriter, _ *http.Request) {
		if err := charge(pay); err != nil {
			http.Error(w, "payment failed", http.StatusInternalServerError)
		}
	})
	return mux
}

func charge(pay logger) error {
	pay.Debug("calling payments", "url", paymentsURL, "authorization", bearer)
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err = post(paymentsURL, bearer); err == nil {
			return nil
		}
		pay.Warn(fmt.Sprintf("payment provider timeout, retrying (attempt %d of 3)", attempt))
	}
	err = fmt.Errorf("charge order 42: %w", err)
	pay.Error("payment failed for card 4111 1111 1111 1111", err)
	return err
}

func post(url, authorization string) error {
	req, err := http.NewRequest(http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", authorization)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func send(method, url string) error {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	return err
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func accessLog(l logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.Debug("request started", "method", r.Method, "path", r.URL.Path)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		l.Info("request completed", "method", r.Method, "path", r.URL.Path, "status", rec.status)
	})
}
