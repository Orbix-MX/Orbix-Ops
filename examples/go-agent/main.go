package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

type config struct {
	Port        string
	Version     string
	AIBaseURL   string
	AIAPIKey    string
	AIModel     string
	AgentAPIKey string
}

func loadConfig() config {
	return config{
		Port:        envOr("PORT", "8080"),
		Version:     envOr("APP_VERSION", "1.0.0"),
		AIBaseURL:   strings.TrimRight(envOr("AI_BASE_URL", "http://127.0.0.1:11434/v1"), "/"),
		AIAPIKey:    os.Getenv("AI_API_KEY"),
		AIModel:     envOr("AI_MODEL", "llama3.2"),
		AgentAPIKey: os.Getenv("AGENT_API_KEY"),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

type chatRequest struct {
	Message      string `json:"message"`
	SystemPrompt string `json:"system_prompt,omitempty"`
}

type chatResponse struct {
	Reply   string `json:"reply"`
	Model   string `json:"model"`
	Version string `json:"version"`
}

func main() {
	cfg := loadConfig()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	httpClient := &http.Client{Timeout: 60 * time.Second}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":       "ok",
			"service":      "orbix-go-agent",
			"version":      cfg.Version,
			"provider_url": cfg.AIBaseURL,
			"auth_enabled": cfg.AgentAPIKey != "",
		})
	})

	mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"service": "orbix-go-agent",
			"version": cfg.Version,
			"model":   cfg.AIModel,
		})
	})

	mux.HandleFunc("POST /agent/chat", func(w http.ResponseWriter, r *http.Request) {
		if cfg.AgentAPIKey != "" {
			expected := []byte("Bearer " + cfg.AgentAPIKey)
			provided := []byte(r.Header.Get("Authorization"))
			if len(provided) != len(expected) || subtle.ConstantTimeCompare(provided, expected) != 1 {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}
		}

		var req chatRequest
		dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
		if err := dec.Decode(&req); err != nil || strings.TrimSpace(req.Message) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "message is required"})
			return
		}
		sysPrompt := req.SystemPrompt
		if sysPrompt == "" {
			sysPrompt = "You are a concise, helpful Go AI assistant deployed on Orbix Deploy."
		}

		payload, _ := json.Marshal(map[string]any{
			"model": cfg.AIModel,
			"messages": []map[string]string{
				{"role": "system", "content": sysPrompt},
				{"role": "user", "content": req.Message},
			},
			"temperature": 0.2,
		})

		upReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, cfg.AIBaseURL+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		upReq.Header.Set("Content-Type", "application/json")
		if cfg.AIAPIKey != "" {
			upReq.Header.Set("Authorization", "Bearer "+cfg.AIAPIKey)
		}

		upResp, err := httpClient.Do(upReq)
		if err != nil {
			logger.Error("upstream AI provider unreachable", slog.String("error", err.Error()))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error": fmt.Sprintf("AI provider unreachable at %s", cfg.AIBaseURL),
			})
			return
		}
		defer upResp.Body.Close()

		if upResp.StatusCode >= 400 {
			writeJSON(w, http.StatusBadGateway, map[string]string{
				"error": fmt.Sprintf("AI provider returned HTTP %d", upResp.StatusCode),
			})
			return
		}

		var parsed struct {
			Model   string `json:"model"`
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.NewDecoder(io.LimitReader(upResp.Body, 4<<20)).Decode(&parsed); err != nil || len(parsed.Choices) == 0 {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unexpected AI provider response"})
			return
		}
		model := parsed.Model
		if model == "" {
			model = cfg.AIModel
		}
		writeJSON(w, http.StatusOK, chatResponse{
			Reply:   parsed.Choices[0].Message.Content,
			Model:   model,
			Version: cfg.Version,
		})
	})

	addr := "127.0.0.1:" + cfg.Port
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("starting go-agent",
			slog.String("version", cfg.Version),
			slog.String("addr", addr),
			slog.String("model", cfg.AIModel),
			slog.String("provider", cfg.AIBaseURL),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down go-agent gracefully")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	logger.Info("go-agent stopped")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
