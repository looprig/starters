// Command browser-app is a single-process, multi-user Looprig web app built
// on github.com/looprig/stack: Factory, an in-process Host running a harness
// agent with file tools, local durable storage, development-only sign-in, and
// a React UI.
//
//	go run .                     # keyless, scripted model
//	LOOPRIG_PROVIDER=anthropic LOOPRIG_MODEL=... LOOPRIG_API_KEY=... go run .
//
// If you add sandboxed tools (Bash through github.com/looprig/sandbox), call
// sandbox.Init() as the very first statement of main: on Linux the sandbox
// refuses to build an executor without it. This agent runs no commands.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

// shutdownBudget bounds Stop. It must exceed the Host's drain Grace plus two
// IdleBoundary periods (10s + 2×5s at the stack defaults): a session waiting
// at a gate is abandoned only after Grace, with the gate preserved for the
// next start. Give your platform's termination grace (Kubernetes
// terminationGracePeriodSeconds, systemd TimeoutStopSec) at least as much.
const shutdownBudget = 30 * time.Second

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "browser-app:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := envOr("LOOPRIG_ADDR", "127.0.0.1:8080")
	dataDir, err := filepath.Abs(envOr("LOOPRIG_DATA", "data"))
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	provider, err := providerFromEnv()
	if err != nil {
		return err
	}
	client, selected, err := newModel(provider)
	if err != nil {
		return err
	}
	// WARN is the minimum: the stack refuses a development identity whose
	// warning banner would be discarded.
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	app, dev, err := Start(ctx, Config{
		DataDir:  dataDir,
		Tenant:   "dev",
		DevToken: os.Getenv("LOOPRIG_DEV_TOKEN"),
		// The page's own origin, plus the Vite dev server (npm run dev).
		Origins:  []string{"http://localhost:" + port, "http://127.0.0.1:" + port, "http://localhost:5173", "http://127.0.0.1:5173"},
		ReadOnly: os.Getenv("LOOPRIG_READ_ONLY") == "1",
		Client:   client,
		Model:    selected,
		Logger:   logger,
	})
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return errors.Join(err, app.Stop(context.Background()))
	}
	server := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()

	// The dev token is a credential, so it is never printed. Set
	// LOOPRIG_DEV_TOKEN to choose it; otherwise the minted one is written to
	// a 0600 file in the data directory.
	whereToFind := "$LOOPRIG_DEV_TOKEN"
	if os.Getenv("LOOPRIG_DEV_TOKEN") == "" {
		tokenFile := filepath.Join(dataDir, "dev-token")
		if err := writeSecret(tokenFile, dev.Token()); err != nil {
			return errors.Join(err, app.Stop(context.Background()))
		}
		whereToFind = "$(cat " + tokenFile + ")"
	}
	fmt.Printf("browser-app listening on http://%s (model %s/%s, data in %s)\n", addr, selected.Provider, selected.Name, dataDir)
	fmt.Printf("DEV sign-in (development only): http://%s/dev/login, any username, token %s\n", addr, whereToFind)
	fmt.Printf("curl -H \"Authorization: Bearer alice:%s\" http://%s/v1/sessions\n", whereToFind, addr)

	select {
	case <-ctx.Done():
	case err = <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "browser-app: listener:", err)
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), shutdownBudget)
	defer cancel()
	// Stop the stack first: it fences new commands and closes browser links
	// while the listener is still up, then drains the Host.
	return errors.Join(app.Stop(shutdown), server.Shutdown(shutdown))
}

// writeSecret writes value to path, readable by its owner only.
func writeSecret(path, value string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- path is the operator's data directory
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		return errors.Join(err, f.Close())
	}
	_, err = f.WriteString(value + "\n")
	return errors.Join(err, f.Close())
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
