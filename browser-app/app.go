package main

// app.go is the whole composition, through github.com/looprig/stack:
// Factory (the public API and browser realtime link), one in-process pooled
// Host running the agent, local durable storage and development-only sign-in.
// Factory still reaches the Host over a loopback HostLink WebSocket, so the
// two talk only through Core records and SessionStore, as they would across
// machines.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"

	sessionwire "github.com/looprig/core/sessionwire/v1"
	"github.com/looprig/fsstore"
	"github.com/looprig/harness/pkg/workspacestore"
	"github.com/looprig/host"
	"github.com/looprig/host/department"
	"github.com/looprig/inference"
	"github.com/looprig/inference/model"
	"github.com/looprig/stack"
	"github.com/looprig/stack/devauth"
	"github.com/looprig/stack/localdisk"
)

const (
	// agentID is what a create request names.
	agentID sessionwire.AgentID = "assistant"
	// compatibilityID names this agent BUILD. A session is restored only
	// onto the same id, so change it when a new build cannot safely replay
	// an old journal.
	compatibilityID department.CompatibilityID = "browser-app/assistant/v1"
)

// Config is everything main reads from the environment.
type Config struct {
	DataDir  string               // holds control/, journal/<tenant>/ and workspaces/
	Tenant   sessionwire.TenantID // the one tenant this process serves
	DevToken string               // "" mints one; see stack/devauth
	Origins  []string             // browser origins trusted by CSRF and ClientLink
	ReadOnly bool                 // read tools only, no write approvals
	Client   inference.Client
	Model    model.Model
	Logger   *slog.Logger // must be enabled at WARN: devauth logs a banner
}

// Start runs the app. The returned stack owns the data directory until Stop.
func Start(ctx context.Context, cfg Config) (*stack.Stack, *devauth.Dev, error) {
	// DEVELOPMENT-ONLY identity: anyone with the token signs in as any
	// username. Replace it with your own stack.Identity before exposing this.
	dev, err := devauth.New(cfg.Tenant, cfg.DevToken)
	if err != nil {
		return nil, nil, err
	}
	// fsstore under DataDir, one process only. A directory written before
	// fsstore v0.6.0 is refused (*localdisk.LegacyDataDirError): move or
	// delete it; there is no migration and retrying cannot help.
	store, err := localdisk.Open(cfg.DataDir)
	if err != nil {
		return nil, nil, err
	}
	snapshots, closeSnapshots, err := openSnapshots(cfg.DataDir)
	if err != nil {
		return nil, nil, errors.Join(err, store.Close())
	}
	// The stack closes Storage last, after Factory and Host have stopped;
	// the snapshot store closes with it.
	closeStore := store.Close
	store.Close = func() error { return errors.Join(closeSnapshots(), closeStore()) }
	agent := &agentFactory{client: cfg.Client, model: cfg.Model, readOnly: cfg.ReadOnly, snapshots: snapshots}
	app, err := stack.Start(ctx, stack.Options{
		Storage:  store, // Start owns it now, and closes it on failure
		Tenants:  []sessionwire.TenantID{cfg.Tenant},
		Identity: dev.Identity(),
		Agents: []stack.Agent{{
			ID:            agentID,
			Compatibility: compatibilityID,
			Capabilities: department.Capabilities{
				// Host creates <data>/workspaces/<tenant>/<session>.
				RequiresWorkspace: true,
				// Tool output is held in memory under limits the tools
				// enforce (readGuard caps ReadFile). A tool with unbounded
				// output must stream it instead, or it cannot share a Host.
				CaptureSafety: department.CaptureSafetyBoundedMaterialized,
			},
			Define: agent.define,
		}},
		// Stream text, reasoning and tool steps to every viewer.
		Live:    &host.LiveTextOptions{IncludeReasoning: true, IncludeToolSteps: true},
		UI:      dev.Routes(spaHandler()),
		Origins: cfg.Origins,
		Logger:  cfg.Logger,
		// devauth is development-only; this explicit opt-in is what allows it.
		AllowDevelopmentIdentity: true,
	})
	return app, dev, err
}

// openSnapshots opens the workspace snapshot store: a separate fsstore root,
// <DataDir>/snapshots, beside the roots localdisk manages.
func openSnapshots(dataDir string) (*workspacestore.Store, func() error, error) {
	root := filepath.Join(dataDir, "snapshots")
	disk, err := fsstore.Open(fsstore.Options{Root: root})
	if errors.Is(err, fsstore.ErrLegacyLayout) {
		return nil, nil, fmt.Errorf("%s holds data from before fsstore v0.6.0; there is no migration, so move or delete %s: %w", root, dataDir, err)
	}
	if err != nil {
		return nil, nil, err
	}
	snapshots, err := workspacestore.Open(disk.Backend().Blobs)
	if err != nil {
		return nil, nil, errors.Join(err, disk.Close())
	}
	return snapshots, disk.Close, nil
}
