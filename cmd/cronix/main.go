package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"cronix/internal/api"
	"cronix/internal/cli"
	"cronix/internal/controller"
	"cronix/internal/runstore"
	"cronix/internal/store"
)

const (
	defaultStorePath = "/data/jobs.json"
	defaultRunsPath  = "/data/runs.json"
	defaultHTTPAddr  = ":8080"
	defaultCurlPath  = "/usr/local/bin/curl"
)

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func envDuration(name string, def time.Duration) time.Duration {
	if v := os.Getenv(name); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}

func insecurePasswordWarning() string {
	switch os.Getenv("CRONIX_PASSWORD") {
	case "":
		return `CRONIX_PASSWORD is not set; using the default password "admin". Set CRONIX_PASSWORD before exposing the UI.`
	case "admin":
		return `CRONIX_PASSWORD is set to the insecure default "admin". Set a strong password before exposing the UI.`
	}
	return ""
}

func resolveCurlPath() string {
	if v := os.Getenv("CURL_PATH"); v != "" {
		return v
	}
	if p, err := exec.LookPath("curl"); err == nil {
		return p
	}
	return defaultCurlPath
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "cli" {
		os.Exit(cli.RunCLI(os.Args[2:]))
	}

	token := os.Getenv("CRONIX_API_TOKEN")
	if strings.TrimSpace(token) == "" {
		log.Fatalf("CRONIX_API_TOKEN is required; refusing to start")
	}

	storePath := envOr("CRONIX_STORE_PATH", defaultStorePath)
	runsPath := envOr("CRONIX_RUNS_PATH", defaultRunsPath)
	httpAddr := envOr("CRONIX_HTTP_ADDR", defaultHTTPAddr)
	curlPath := resolveCurlPath()
	if warn := insecurePasswordWarning(); warn != "" {
		log.Printf("warning: %s", warn)
	}

	ctrl, err := controller.NewController(store.NewFileStore(storePath), runstore.NewFileRunStore(runsPath), curlPath)
	if err != nil {
		log.Fatalf("startup error: %v", err)
	}

	jobs := ctrl.List()
	log.Printf("cronix started with %d job(s)", len(jobs))
	if len(jobs) == 0 {
		log.Printf("no jobs configured; add one with '/cronix cli add' or the web UI at http://%s", httpAddr)
	}
	ctrl.Start()

	srv := &http.Server{
		Addr:         httpAddr,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 5 * time.Minute,
		IdleTimeout:  120 * time.Second,
		Handler: api.NewServer(ctrl, api.AuthConfig{
			Token:      token,
			Username:   envOr("CRONIX_USERNAME", "admin"),
			Password:   envOr("CRONIX_PASSWORD", "admin"),
			SessionTTL: envDuration("CRONIX_SESSION_TTL", 24*time.Hour),
		}),
	}
	go func() {
		log.Printf("api listening on %s", httpAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("api server: %v", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	<-ctx.Done()

	log.Printf("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("api server shutdown: %v", err)
	}

	done := ctrl.Stop()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		log.Printf("in-flight jobs did not finish in 10s; exiting")
	}
	log.Printf("bye")
}
