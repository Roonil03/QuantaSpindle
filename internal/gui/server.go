// Package gui serves the local QuantaSpindle browser interface.
package gui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"time"
)

const (
	maxRunBody     = 8 << 10
	maxRunDuration = 60 * time.Second
)

// Serve prints the private loopback launch URL and serves the GUI until ctx is canceled.
func Serve(ctx context.Context, output io.Writer) error {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen for local GUI: %w", err)
	}
	defer listener.Close()

	host := listener.Addr().String()
	var secret [32]byte
	rand.Read(secret[:])
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	if _, err := fmt.Fprintln(output, "http://"+host+"/#session="+token); err != nil {
		return errors.New("could not write the local GUI launch URL")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	server := &http.Server{
		Handler:           newHandler(host, token, maxRunDuration, simulate),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      maxRunDuration + 15*time.Second,
		IdleTimeout:       30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	defer server.Close()

	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return fmt.Errorf("serve local GUI: %w", err)
	case <-ctx.Done():
		shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := server.Shutdown(shutdown); err != nil {
			return fmt.Errorf("shut down local GUI: %w", err)
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve local GUI: %w", err)
		}
		return nil
	}
}

func newHandler(host, token string, runTimeout time.Duration, run func(context.Context, runInput) (runResult, error)) http.Handler {
	static := newStaticHandler()
	active := make(chan struct{}, 1)
	origin := "http://" + host
	authorization := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'; form-action 'self'")
		if r.Host != host {
			writeAPIError(w, http.StatusForbidden, "invalid host for the local GUI")
			return
		}
		if r.URL.Path != "/api/run" {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			static.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			writeAPIError(w, http.StatusMethodNotAllowed, "use POST to run a simulation")
			return
		}
		origins := r.Header.Values("Origin")
		site := r.Header.Get("Sec-Fetch-Site")
		if len(origins) > 1 || (len(origins) == 1 && origins[0] != origin) || site == "cross-site" || site == "same-site" {
			writeAPIError(w, http.StatusForbidden, "run requests must come from the local GUI origin")
			return
		}
		credentials := r.Header.Values("Authorization")
		if len(credentials) != 1 || subtle.ConstantTimeCompare([]byte(credentials[0]), authorization) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeAPIError(w, http.StatusUnauthorized, "open the full URL printed by QuantaSpindle to run a simulation")
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			writeAPIError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
			return
		}

		var input *runInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRunBody))
		decoder.DisallowUnknownFields()
		err = decoder.Decode(&input)
		if err == nil && input != nil {
			var trailing json.RawMessage
			if err = decoder.Decode(&trailing); err == io.EOF {
				err = nil
			} else if err == nil {
				err = errors.New("trailing JSON")
			}
		} else if err == nil {
			err = errors.New("null JSON body")
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeAPIError(w, http.StatusRequestEntityTooLarge, "simulation request exceeds 8 KiB")
			} else {
				writeAPIError(w, http.StatusBadRequest, "expected one simulation JSON object: "+err.Error())
			}
			return
		}

		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			writeAPIError(w, http.StatusConflict, "a simulation is already running")
			return
		}
		if r.Context().Err() != nil {
			writeAPIError(w, http.StatusServiceUnavailable, "simulation canceled")
			return
		}
		runContext, cancel := context.WithTimeout(r.Context(), runTimeout)
		defer cancel()
		result, err := run(runContext, *input)
		switch runContext.Err() {
		case context.DeadlineExceeded:
			writeAPIError(w, http.StatusGatewayTimeout, "the simulation exceeded the time limit. Reduce the scenario count or time steps and try again")
			return
		case context.Canceled:
			writeAPIError(w, http.StatusServiceUnavailable, "simulation canceled")
			return
		}
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, errInvalidInput) {
				status = http.StatusBadRequest
			}
			writeAPIError(w, status, err.Error())
			return
		}
		data, err := json.Marshal(result)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "could not encode simulation results")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
}

func writeAPIError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error string `json:"error"`
	}{message})
}
