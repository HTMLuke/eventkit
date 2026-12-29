package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"eventkit/internal/httpapi"
	"eventkit/internal/postgres"
	"eventkit/internal/service"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	logger := newLogger()
	if len(os.Args) > 1 && os.Args[1] == "reset-initial-admin" {
		if err := resetInitialAdmin(); err != nil {
			logger.Error("reset initial admin", "error", err)
			os.Exit(1)
		}
		logger.Info("initial admin login reset; second factors and sessions cleared")
		return
	}
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func resetInitialAdmin() error {
	username := os.Getenv("INITIAL_ADMIN_USERNAME")
	password := os.Getenv("INITIAL_ADMIN_PASSWORD")
	if username == "" || password == "" {
		return errors.New("set INITIAL_ADMIN_USERNAME and INITIAL_ADMIN_PASSWORD before resetting the initial admin")
	}
	databaseURL, err := configuredDatabaseURL(os.Getenv("DATABASE_URL"), os.Getenv("POSTGRES_PASSWORD"))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := postgres.New(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer store.Close()
	auth, err := service.NewAuthService(store, os.Getenv("AUTH_ENCRYPTION_KEY"), webAuthnConfig())
	if err != nil {
		return err
	}
	return auth.ResetInitialAdmin(ctx, username, password)
}

func run(logger *slog.Logger) error {
	databaseURL, err := configuredDatabaseURL(os.Getenv("DATABASE_URL"), os.Getenv("POSTGRES_PASSWORD"))
	if err != nil {
		return err
	}
	startupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := postgres.New(startupCtx, databaseURL)
	if err != nil {
		return err
	}
	defer store.Close()

	auth, err := service.NewAuthService(store, os.Getenv("AUTH_ENCRYPTION_KEY"), webAuthnConfig())
	if err != nil {
		return err
	}
	if err := auth.EnsureInitialAdmin(startupCtx, os.Getenv("INITIAL_ADMIN_USERNAME"), os.Getenv("INITIAL_ADMIN_PASSWORD")); err != nil {
		return err
	}
	cookieSecure, err := strconv.ParseBool(env("AUTH_COOKIE_SECURE", "true"))
	if err != nil {
		return fmt.Errorf("parse AUTH_COOKIE_SECURE: %w", err)
	}
	settingsService := service.NewSettingsService(store)
	eventService := service.NewEventService(store)
	handler := httpapi.NewRouter(logger, auth, cookieSecure,
		httpapi.NewDashboardController(service.NewDashboardService(store), logger),
		httpapi.NewMaterialController(service.NewMaterialService(store), logger),
		httpapi.NewEventController(eventService, logger),
		httpapi.NewPackingController(service.NewPackingService(store), logger),
		httpapi.NewDocumentController(service.NewDocumentService(store), logger, httpapiSeller()).WithSettings(settingsService).WithEvents(eventService),
		httpapi.NewTagController(service.NewTagService(store), logger),
		httpapi.NewCaseController(service.NewCaseService(store), logger),
		httpapi.NewCustomerController(service.NewCustomerService(store), logger),
		httpapi.NewSetController(service.NewSetService(store), logger),
		httpapi.NewSettingsController(settingsService, logger),
		httpapi.NewStaffController(service.NewStaffService(store), logger),
	)
	server := &http.Server{
		Addr:              env("HTTP_ADDR", ":8080"),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("server listening", "address", server.Addr)
		serverErrors <- server.ListenAndServe()
	}()

	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
	case <-stopCtx.Done():
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
	}
	return nil
}

func webAuthnConfig() service.WebAuthnConfig {
	origins := strings.Split(env("WEBAUTHN_RP_ORIGINS", "http://localhost:8080,http://localhost:8079"), ",")
	for i := range origins {
		origins[i] = strings.TrimSpace(origins[i])
	}
	return service.WebAuthnConfig{
		RPID: env("WEBAUTHN_RP_ID", "localhost"), RPOrigins: origins,
		RPName: env("WEBAUTHN_RP_NAME", "Eventkit"),
	}
}

func configuredDatabaseURL(configured, password string) (string, error) {
	const legacyURL = "postgres://eventkit:eventkit@localhost:5432/eventkit?sslmode=disable"
	configured = strings.TrimSpace(configured)
	password = strings.TrimSpace(password)
	if configured != "" && configured != legacyURL {
		return configured, nil
	}
	if password == "" {
		if configured == legacyURL {
			return configured, nil
		}
		return "", errors.New("set POSTGRES_PASSWORD or configure DATABASE_URL")
	}
	return (&url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword("eventkit", password),
		Host:     "localhost:5432",
		Path:     "/eventkit",
		RawQuery: "sslmode=disable",
	}).String(), nil
}

func httpapiSeller() httpapi.SellerConfig {
	return httpapi.SellerConfig{
		Name:        env("SELLER_NAME", "Eventkit Demo Company"),
		Street:      env("SELLER_STREET", "Event Street 1"),
		PostalCode:  env("SELLER_POSTAL_CODE", "10115"),
		City:        env("SELLER_CITY", "Berlin"),
		CountryCode: env("SELLER_COUNTRY_CODE", "DE"),
		VATID:       env("SELLER_VAT_ID", "DE123456789"),
	}
}

func newLogger() *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(env("LOG_LEVEL", "info")) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}

func env(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func healthcheck() int {
	address := env("HEALTHCHECK_URL", "http://127.0.0.1:8080/api/healthz")
	client := http.Client{Timeout: 2 * time.Second}
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return 1
	}
	response, err := client.Do(request)
	if err != nil {
		return 1
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
