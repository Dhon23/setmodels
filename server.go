package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

//go:embed index.html
var indexFS embed.FS

func main() {

	if len(os.Args) > 1 && os.Args[1] == "tui" {
		runTUI()
		return
	}
	addr := flag.String("addr", "127.0.0.1:8090", "listen address")
	flag.Parse()

	path, serr := stateFilePath()
	if serr != nil {
		log.Fatalf("state file path: %v", serr)
	}
	store, serr := newStateStore(path)
	if serr != nil {

		log.Printf("warning: %v (continuing with defaults)", serr)
	}
	defaultStore = store

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", handleIndex)
	mux.HandleFunc("POST /api/fetch", handleFetch)
	mux.HandleFunc("POST /api/config", handleConfig)
	mux.HandleFunc("POST /api/registered", handleRegistered)
	mux.HandleFunc("POST /api/apply", handleApply)
	mux.HandleFunc("POST /api/file", handleFile)
	mux.HandleFunc("POST /api/format", handleFormat)
	mux.HandleFunc("GET /api/fx", handleFX)
	mux.HandleFunc("POST /api/backup", handleBackup)
	mux.HandleFunc("GET /api/state", handleStateGet)
	mux.HandleFunc("PUT /api/state", handleStatePut)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           guardLocal(logRequests(mux)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	slog.Info("setmodels listening", "addr", *addr, "state", path)
	log.Fatal(srv.ListenAndServe())
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		slog.Info("request", "method", r.Method, "path", r.URL.Path, "duration", time.Since(start))
	})
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" {
		return false
	}
	if ipHost, _, err := net.SplitHostPort(h); err == nil {
		h = ipHost
	}
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func guardLocal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if !isLoopbackHost(r.Host) {
			slog.Warn("rejected non-local host", "host", r.Host, "path", r.URL.Path)
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !isLoopbackHost(u.Host) || u.Scheme != "http" {
					slog.Warn("rejected bad origin", "origin", origin, "path", r.URL.Path)
					http.Error(w, "forbidden origin", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, must-revalidate")
	if err := indexTmpl.Execute(w, presetList()); err != nil {
		slog.Error("index template", "err", err)
	}
}

func fetchModels(ctx context.Context, providerName, baseURL, path, apiKey string) (models []modelInfo, status int, fetchErr error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return nil, http.StatusBadRequest, errors.New("base URL must start with http:// or https://")
	}
	u, err := url.Parse(base + "/" + strings.TrimLeft(strings.TrimSpace(path), "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("invalid URL %q", u.String())
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, http.StatusBadRequest, fmt.Errorf("invalid URL %q: %w", u.String(), err)
	}
	if key := strings.TrimSpace(apiKey); key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
		httpReq.Header.Set("x-api-key", key)
	}

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, http.StatusBadGateway, fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, http.StatusBadGateway, fmt.Errorf("provider returned HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, http.StatusBadGateway, fmt.Errorf("reading response: %w", err)
	}

	models, err = findProvider(providerName).ParseModels(body)
	if err != nil {
		return nil, http.StatusBadGateway, fmt.Errorf("could not parse model list: %w", err)
	}
	if len(models) == 0 {
		return nil, http.StatusOK, errors.New("provider returned an empty model list")
	}

	stampReleaseDates(ctx, providerName, models, defaultModelsDev)
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, http.StatusOK, nil
}

func handleFetch(w http.ResponseWriter, r *http.Request) {
	var req fetchRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, fetchResult{Error: "invalid request body"})
		return
	}
	models, status, ferr := fetchModels(r.Context(), req.Provider, req.BaseURL, req.Path, req.APIKey)
	if ferr != nil {
		if status == http.StatusOK {
			writeJSON(w, status, fetchResult{Error: ferr.Error(), Models: models})
		} else {
			writeJSON(w, status, fetchResult{Error: ferr.Error()})
		}
		return
	}
	writeJSON(w, http.StatusOK, fetchResult{Models: models})
}

func handleConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider string      `json:"provider"`
		BaseURL  string      `json:"baseUrl"`
		Models   []modelInfo `json:"models"`
		EnvVar   string      `json:"envVar"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	models := make([]modelInfo, 0, len(req.Models))
	for _, m := range req.Models {
		if id := strings.TrimSpace(m.ID); id != "" {
			m.ID = id
			models = append(models, m)
		}
	}
	if len(models) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at least one model is required"})
		return
	}
	envVar := strings.TrimSpace(req.EnvVar)
	if envVar == "" {
		envVar = "API_KEY"
	}
	base := strings.TrimSpace(req.BaseURL)
	prov := strings.TrimSpace(req.Provider)
	if prov == "" {
		prov = "custom"
	}

	writeJSON(w, http.StatusOK, map[string]any{"snippets": configSnippets(prov, base, models, envVar)})
}

func handleRegistered(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tool string `json:"tool"`
		Path string `json:"path"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	t, err := findTarget(req.Tool)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	ids, err := t.Registered(req.Path, req.Slug)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"models": []string{}, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": ids})
}

func handleApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tool   string      `json:"tool"`
		Path   string      `json:"path"`
		Slug   string      `json:"slug"`
		Prov   string      `json:"prov"`
		Base   string      `json:"base"`
		EnvVar string      `json:"envVar"`
		Models []modelInfo `json:"models"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if defaultStore != nil {
		snap := defaultStore.Snapshot()
		if sess := snap.ActiveSession(); sess != nil {
			want := strings.TrimSpace(sess.Slug)
			got := strings.TrimSpace(req.Slug)
			if want != "" && got != want {
				writeJSON(w, http.StatusConflict, map[string]string{
					"error": fmt.Sprintf("provider session mismatch: active session is %q (%s) but this apply targets provider %q — switch the provider session first; nothing was written", want, snap.ActiveProvider, got),
				})
				return
			}
		}
	}
	t, err := findTarget(req.Tool)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	envVar := strings.TrimSpace(req.EnvVar)
	if envVar == "" {
		envVar = "API_KEY"
	}
	if len(req.Models) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at least one model is required — configs cannot be emptied to zero models"})
		return
	}
	ids, err := t.Apply(applyRequest{Path: req.Path, Slug: req.Slug, Prov: strings.TrimSpace(req.Prov), Base: strings.TrimSpace(req.Base), Models: req.Models, EnvVar: envVar})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": ids})
}

func handleFile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tool string `json:"tool"`
		Path string `json:"path"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	t, err := findTarget(req.Tool)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	path := strings.TrimSpace(req.Path)
	slug := strings.TrimSpace(req.Slug)
	data, err := t.ReadFile(path, slug)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"content": "", "path": t.FilePath(path, slug), "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": string(data), "path": t.FilePath(path, slug)})
}

func handleFormat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tool string `json:"tool"`
		Path string `json:"path"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	t, err := findTarget(req.Tool)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	path := strings.TrimSpace(req.Path)
	slug := strings.TrimSpace(req.Slug)
	data, err := t.ReadFile(path, slug)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"content": "", "path": t.FilePath(path, slug), "formatted": false, "error": err.Error()})
		return
	}
	formatted, ferr := formatConfigText(req.Tool, data)
	if ferr != nil {
		writeJSON(w, http.StatusOK, map[string]any{"content": string(data), "path": t.FilePath(path, slug), "formatted": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": formatted, "path": t.FilePath(path, slug), "formatted": true})
}

func handleFX(w http.ResponseWriter, r *http.Request) {
	from := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("from")))
	to := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("to")))
	if from == "" {
		from = "USD"
	}
	if to == "" {
		to = "IDR"
	}
	rate, err := defaultFX.Rate(from, to)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rate)
}

func handleBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tool string `json:"tool"`
		Path string `json:"path"`
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	path := strings.TrimSpace(req.Path)
	if req.Tool != "" {
		t, err := findTarget(req.Tool)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		path = t.FilePath(path, strings.TrimSpace(req.Slug))
	} else {
		path = expandPath(path)
	}
	backup, err := manualBackup(path)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"backup": backup})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("encode json", "err", err)
	}
}

func clampLimit(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if hi > 0 && v > hi {
		return hi
	}
	return v
}

var indexTmpl = template.Must(template.ParseFS(indexFS, "index.html"))
