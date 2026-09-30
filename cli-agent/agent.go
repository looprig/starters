package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/looprig/core/content"
	"github.com/looprig/core/uuid"
	"github.com/looprig/harness/pkg/event"
	"github.com/looprig/harness/pkg/gate"
	"github.com/looprig/harness/pkg/loop"
	"github.com/looprig/harness/pkg/rig"
	"github.com/looprig/harness/pkg/session"
	"github.com/looprig/inference"
	"github.com/looprig/inference/model"
	"github.com/looprig/tools"
)

const agentName = "assistant"

const systemPrompt = `You are a coding assistant working in one repository.
Use Glob, Grep and ReadFile to inspect it before answering. Paths are relative
to the repository root. When asked to change a file, use EditFile or WriteFile;
the user approves each write unless they chose "always" for a matching write
earlier in this run.`

type agentConfig struct {
	Root     string // the repository the agent works in (shared workspace)
	ReadOnly bool   // omit the write tools and use loop.WithReadOnlyAccess
	// Approver answers each write the agent asks to make (see stdinApprover
	// in main.go). Unused with ReadOnly.
	Approver gate.Approver
	Client   inference.Client
	Model    model.Model
	Stores   *stores
}

// defineRig assembles the design-time rig: one loop with the standard file
// tools, its access gate, and the durable stores.
func defineRig(cfg agentConfig) (*rig.Rig, error) {
	readTools := []loop.Option{loop.WithTools(
		tools.GlobDefinition(readGuard{}),
		tools.GrepDefinition(readGuard{}),
		tools.ReadFileDefinition(readGuard{}),
	)}
	// Every tool call passes through the loop's access gate; a loop with no
	// gate fails every call closed (the model just sees "permission denied").
	// Each branch below is one option, and both derive the loop's policy
	// revision from the roots, so a restored session notices a changed root.
	var access []loop.Option
	if cfg.ReadOnly {
		// Reads inside Root run; everything else is denied.
		access = []loop.Option{loop.WithReadOnlyAccess(cfg.Root)}
	} else {
		access = []loop.Option{
			loop.WithTools(tools.EditFileDefinition(), tools.WriteFileDefinition()),
			// Reads inside Root run, writes inside Root ask cfg.Approver, and
			// everything else (paths outside Root, commands, network) is
			// denied. "Approve always" is remembered in memory for this
			// session while the process runs (Rules left nil); it never widens
			// access past Root.
			loop.WithWorkspaceAccess(loop.WorkspaceAccess{Roots: []string{cfg.Root}, Approver: cfg.Approver}),
		}
	}
	options := []loop.Option{
		loop.WithName(agentName),
		loop.WithSystem(systemPrompt),
		loop.WithInference(cfg.Client, cfg.Model),
	}
	options = append(options, readTools...)
	options = append(options, access...)
	agent, err := loop.Define(options...)
	if err != nil {
		return nil, fmt.Errorf("define loop: %w", err)
	}
	return rig.Define(
		rig.WithLoops(agent),
		rig.WithPrimers(agentName),
		rig.WithSessionStore(cfg.Stores.sessions),
		// The file tools need a workspace. A shared workspace is an existing
		// directory (your repo) that humans and other tools also touch, so the
		// rig takes no exclusive lease on it. The rig requires a snapshot
		// policy; manual means it never copies the repo on its own.
		rig.WithSharedWorkspace(cfg.Stores.workspaces, cfg.Root),
		rig.WithSnapshots(rig.SnapshotPolicy{Trigger: rig.SnapshotManual}),
	)
}

// openSession creates a new session, or restores resumeID from the journal.
func openSession(ctx context.Context, r *rig.Rig, resumeID string) (session.SessionController, error) {
	if resumeID == "" {
		return r.NewSession(ctx)
	}
	id, err := uuid.Parse(resumeID)
	if err != nil {
		return nil, fmt.Errorf("--resume: %w", err)
	}
	return r.RestoreSession(ctx, id)
}

// runTurn submits one user message and streams the turn to out until it
// ends. Write approvals do not pass through here: the access gate calls
// agentConfig.Approver directly. A failed turn is returned as an error; the
// session stays usable.
func runTurn(ctx context.Context, live session.SessionController, text string, out io.Writer) error {
	events, err := live.SubscribeEvents(event.EventFilter{
		Ephemeral: event.LoopScope{All: true}, // token deltas and tool lifecycle
		Enduring:  event.LoopScope{All: true}, // gates and turn terminals
	})
	if err != nil {
		return err
	}
	defer func() { _ = events.Close() }()
	if _, err := live.Submit(ctx, []content.Block{&content.TextBlock{Text: text}}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case delivery, ok := <-events.Events():
			if !ok {
				return errors.Join(errors.New("event stream closed before the turn ended"), events.Err())
			}
			switch e := delivery.Event.(type) {
			case event.TokenDelta:
				if chunk, ok := e.Chunk.(*content.TextChunk); ok {
					fmt.Fprint(out, chunk.Text)
				}
			case event.ToolCallStarted:
				fmt.Fprintf(out, "\n[tool] %s %s\n", e.ToolName, e.Summary)
			case event.ToolCallCompleted:
				status := "ok"
				if e.IsError {
					status = firstLine(e.ResultPreview)
				}
				fmt.Fprintf(out, "[tool] %s %s\n", e.ToolName, status)
			case event.TurnDone:
				fmt.Fprintln(out)
				return nil
			case event.TurnFailed:
				fmt.Fprintln(out)
				return fmt.Errorf("turn failed: %w", e.Err)
			case event.TurnInterrupted, event.TurnRejected:
				fmt.Fprintln(out)
				return fmt.Errorf("turn ended: %T", e)
			}
		}
	}
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}

// readGuard is the read-side policy the standard read tools enforce
// themselves: it hides secret-looking files from Glob/Grep/ReadFile and caps
// per-file reads. Paths arrive canonical (absolute, symlink-resolved).
type readGuard struct{}

func (readGuard) DeniedRead(absPath string) bool {
	base := filepath.Base(absPath)
	return base == ".env" || strings.HasPrefix(base, ".env.") ||
		strings.Contains(absPath, string(filepath.Separator)+".git"+string(filepath.Separator))
}

func (readGuard) MaxReadBytes() int64 { return 1 << 20 }
