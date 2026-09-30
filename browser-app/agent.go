package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/looprig/core/uuid"
	"github.com/looprig/harness/pkg/loop"
	"github.com/looprig/harness/pkg/rig"
	"github.com/looprig/harness/pkg/tool"
	"github.com/looprig/harness/pkg/workspacestore"
	"github.com/looprig/inference"
	"github.com/looprig/inference/model"
	"github.com/looprig/stack"
	"github.com/looprig/tools"
)

const systemPrompt = `You are a helpful assistant with a private working directory.
Use Glob, Grep and ReadFile to look at its files, EditFile and WriteFile to
change them (a person approves each write in the browser), and current_time for
the date or time. Paths are relative to the working directory.`

// agentFactory builds the rig for each launch. Every session gets its own
// workspace directory (<data>/workspaces/<tenant>/<session>), which Host
// creates because the agent declares RequiresWorkspace.
type agentFactory struct {
	client   inference.Client
	model    model.Model
	readOnly bool
	// snapshots holds workspace snapshots. Host checkpoints a session's
	// workspace when it releases the session and a restore materializes it
	// from here, so it must be durable (see openSnapshots in app.go).
	snapshots *workspacestore.Store
}

// define is stack.Agent.Define: it runs for every create and every restore.
func (a *agentFactory) define(_ context.Context, b stack.Binding) (*rig.Rig, error) {
	if b.WorkspaceRoot == "" {
		return nil, fmt.Errorf("session %s has no workspace; the agent must declare RequiresWorkspace", b.Session)
	}
	options := []loop.Option{
		loop.WithName("assistant"),
		loop.WithSystem(systemPrompt),
		loop.WithInference(a.client, a.model),
		loop.WithTools(
			currentTimeDefinition(),
			tools.GlobDefinition(readGuard{}),
			tools.GrepDefinition(readGuard{}),
			tools.ReadFileDefinition(readGuard{}),
		),
	}
	if a.readOnly {
		// Reads inside the workspace run; everything else is denied.
		options = append(options, loop.WithReadOnlyAccess(b.WorkspaceRoot))
	} else {
		options = append(options,
			loop.WithTools(tools.EditFileDefinition(), tools.WriteFileDefinition()),
			// Reads inside the workspace run. A write inside it opens the
			// loop's durable permission gate: Host publishes it, Factory lists
			// it under /v1/sessions/{sid}/gates, and the browser answers it
			// with a gate_response (Approve / Approve always / Deny). Paths
			// outside the workspace, commands and network are denied. With no
			// Approver or Rules, "always" lasts for this session while the
			// process runs.
			loop.WithWorkspaceAccess(loop.WorkspaceAccess{Roots: []string{b.WorkspaceRoot}}),
		)
	}
	agent, err := loop.Define(options...)
	if err != nil {
		return nil, err
	}
	return rig.Define(
		rig.WithLoops(agent),
		rig.WithPrimers("assistant"),
		// The journal Host and Factory read. A rig journaling anywhere else
		// is invisible to both.
		rig.WithSessionStore(b.Journal),
		// The file tools need a workspace. Host owns the directory's
		// lifetime, so the rig takes no lease on it (shared). The manual
		// policy means the rig never snapshots on its own; Host still
		// checkpoints it on release, into a.snapshots.
		rig.WithSharedWorkspace(a.snapshots, b.WorkspaceRoot),
		rig.WithSnapshots(rig.SnapshotPolicy{Trigger: rig.SnapshotManual}),
	)
}

// readGuard is the read-side policy the standard read tools enforce
// themselves: it hides secret-looking files and caps each read, which is
// what bounds tool output (see CaptureSafety in app.go).
type readGuard struct{}

func (readGuard) DeniedRead(absPath string) bool {
	base := filepath.Base(absPath)
	return base == ".env" || strings.HasPrefix(base, ".env.") ||
		strings.Contains(absPath, string(filepath.Separator)+".git"+string(filepath.Separator))
}

func (readGuard) MaxReadBytes() int64 { return 256 << 10 }

// currentTime is a tool with no side effects, so it requests no capability.
type currentTime struct{}

func currentTimeDefinition() tool.Definition {
	return tool.NewDefinition("current_time", 0, func(context.Context, tool.Bindings) ([]tool.InvokableTool, error) {
		return []tool.InvokableTool{currentTime{}}, nil
	})
}

func (currentTime) Info(context.Context) (*tool.ToolInfo, error) {
	return &tool.ToolInfo{
		Name:   "current_time",
		Desc:   "Returns the server's current date and time in UTC.",
		Schema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, nil
}

// PrepareCall is mandatory under an access gate: a tool that cannot prepare
// a call is denied. An empty requirement list is approved.
func (currentTime) PrepareCall(_ context.Context, id uuid.UUID, _ string) (tool.Request, tool.PreparedArtifact, error) {
	return tool.Request{ToolName: "current_time", Summary: "read the clock", ExecutionID: id.String()}, nil, nil
}

func (currentTime) InvokableRun(context.Context, string) (*tool.ToolResult, error) {
	return tool.TextResult(time.Now().UTC().Format(time.RFC1123)), nil
}
