package main

import (
	"context"
	"sync"

	"github.com/git-slate/git-slate/core/service"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the Wails v2 binding facade exposing core/service methods to the Vue frontend.
// It contains zero business logic and never imports os/exec or internal core packages.
type App struct {
	ctx        context.Context
	mu         sync.Mutex
	projectDir string
	cancelTask context.CancelFunc
	promptCh   chan service.PromptResponse
}

func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	service.InitLanguage("")
	if ws, err := service.New("", "").GetWorkspaceState(); err == nil && ws.ActiveProject != "" {
		a.SetProjectDir(ws.ActiveProject)
	}
}

func (a *App) svc() *service.Service {
	a.mu.Lock()
	dir := a.projectDir
	a.mu.Unlock()
	return service.New(dir, "")
}

// SelectProjectDir opens a native folder picker, adds the directory to open tabs, and returns workspace state.
func (a *App) SelectProjectDir() (*service.WorkspaceState, error) {
	dir, err := wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Select Git Repository",
	})
	if err != nil || dir == "" {
		ws, _ := a.svc().GetWorkspaceState()
		return ws, err
	}
	a.SetProjectDir(dir)
	return a.svc().OpenProject(dir)
}

// GetWorkspaceState returns persisted open project tabs and the active project directory.
func (a *App) GetWorkspaceState() (*service.WorkspaceState, error) {
	ws, err := a.svc().GetWorkspaceState()
	if err == nil && ws != nil && ws.ActiveProject != "" {
		a.SetProjectDir(ws.ActiveProject)
	}
	return ws, err
}

// SwitchProjectTab switches the active project tab and persists it.
func (a *App) SwitchProjectTab(dir string) (*service.WorkspaceState, error) {
	a.SetProjectDir(dir)
	return a.svc().OpenProject(dir)
}

// CloseProjectTab closes a project tab and switches to the next available tab.
func (a *App) CloseProjectTab(dir string) (*service.WorkspaceState, error) {
	ws, err := a.svc().CloseProject(dir)
	if err == nil && ws != nil {
		a.SetProjectDir(ws.ActiveProject)
	}
	return ws, err
}

// SetProjectDir sets the active repository directory.
func (a *App) SetProjectDir(dir string) {
	a.mu.Lock()
	a.projectDir = dir
	a.mu.Unlock()
}

// GetProjectDir returns the currently selected repository directory.
func (a *App) GetProjectDir() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.projectDir
}

// InitConfig creates a starter git-slate.toml in the currently selected project directory.
func (a *App) InitConfig(force bool) (string, error) {
	return a.svc().InitConfig(a.ctx, force)
}

// GetLocaleCatalog fetches the active language dictionary from core/service (single source of truth).
func (a *App) GetLocaleCatalog() (*service.LocaleCatalog, error) {
	return a.svc().GetLocaleCatalog()
}

// SetLanguage updates user-level language preference ("auto" | "zh-CN" | "en") and returns the new catalog.
func (a *App) SetLanguage(mode string) (*service.LocaleCatalog, error) {
	return a.svc().SetLanguage(mode)
}

// GetStatus probes targets and returns live or cached status.
func (a *App) GetStatus(env string) (*service.StatusResult, error) {
	return a.svc().Status(a.ctx, env, a.interaction())
}

// ListTags returns recent git tags for the release wizard dropdown.
func (a *App) ListTags(limit int) (any, error) {
	return a.svc().ListTags(a.ctx, limit)
}

// StartRelease runs a release with event streaming and cancellable context (until atomic switch).
func (a *App) StartRelease(req service.ReleaseRequest) (any, error) {
	taskCtx, cancel := context.WithCancel(a.ctx)
	a.mu.Lock()
	a.cancelTask = cancel
	a.mu.Unlock()
	defer func() {
		cancel()
		a.mu.Lock()
		a.cancelTask = nil
		a.mu.Unlock()
	}()
	return a.svc().Release(taskCtx, req, a.interaction())
}

// CancelActiveTask cancels the running task if it is still in a cancellable phase.
func (a *App) CancelActiveTask() {
	a.mu.Lock()
	cancel := a.cancelTask
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// RespondPrompt delivers the user's modal confirmation response back to core/service.
func (a *App) RespondPrompt(approved bool, input string) {
	a.mu.Lock()
	ch := a.promptCh
	a.mu.Unlock()
	if ch != nil {
		select {
		case ch <- service.PromptResponse{Approved: approved, Input: input}:
		default:
		}
	}
}

// GetLog fetches remote history.log records for a target.
func (a *App) GetLog(env, target string) (any, error) {
	return a.svc().Log(a.ctx, env, target)
}

// Rollback switches a target back to a retained release.
func (a *App) Rollback(req service.RollbackRequest) error {
	return a.svc().Rollback(a.ctx, req, a.interaction())
}

// CheckHost executes read-only redacted host audit.
func (a *App) CheckHost(env, target string) (any, error) {
	return a.svc().CheckHost(a.ctx, env, target, a.interaction())
}

// Doctor runs local environment diagnostics.
func (a *App) Doctor() any {
	return a.svc().Doctor(a.ctx)
}

// ClearStatusCache removes the local last-known status cache file.
func (a *App) ClearStatusCache() error {
	return a.svc().ClearStatusCache()
}

// VersionInfo returns build metadata.
func (a *App) VersionInfo() any {
	return a.svc().VersionInfo()
}

type guiInteraction struct {
	app *App
}

func (a *App) interaction() service.Interaction {
	return &guiInteraction{app: a}
}

func (g *guiInteraction) Emit(ev service.Event) {
	if g.app.ctx != nil {
		wailsRuntime.EventsEmit(g.app.ctx, "slate:event", ev)
	}
}

func (g *guiInteraction) Prompt(ctx context.Context, req service.PromptRequest) (service.PromptResponse, error) {
	ch := make(chan service.PromptResponse, 1)
	g.app.mu.Lock()
	g.app.promptCh = ch
	g.app.mu.Unlock()
	defer func() {
		g.app.mu.Lock()
		g.app.promptCh = nil
		g.app.mu.Unlock()
	}()

	if g.app.ctx != nil {
		wailsRuntime.EventsEmit(g.app.ctx, "slate:prompt", req)
	}
	select {
	case resp := <-ch:
		return resp, nil
	case <-ctx.Done():
		return service.PromptResponse{Approved: false}, ctx.Err()
	}
}
