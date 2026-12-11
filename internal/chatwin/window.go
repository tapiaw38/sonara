package chatwin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	backend "sonara/backend/client"
	"sonara/backend/usage"
	"sonara/internal/convtools"
	"sonara/internal/storage"
	"sonara/internal/winctl"
)

type Provider struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Ready bool   `json:"ready"`
}

type State struct {
	Scope    convtools.Scope `json:"scope"`
	Title    string          `json:"title"`
	Provider string          `json:"provider"`
	Error    string          `json:"error"`
}

type Citation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type QueryEvent struct {
	Name      string     `json:"name"`
	Summary   string     `json:"summary"`
	Citations []Citation `json:"citations"`
}

type App struct {
	mu      sync.Mutex
	ctx     context.Context
	db      *storage.Store
	client  *backend.Client
	state   State
	history []backend.ChatMessage
	active  *question
	wg      sync.WaitGroup
	// overlay keeps this window above the others, separately from the main one.
	overlay winctl.Overlay
	// onTop is what the pin button shows. The window opens pinned.
	onTop atomic.Bool
	// parent is the main window's process: the consultation closes with it.
	// 0 when launched by hand, which keeps the window independent.
	parent atomic.Int64
}

type question struct {
	cancel context.CancelFunc
}

// parseArgs reads the scope and, anywhere in the list, --parent <pid>.
func parseArgs(args []string) (convtools.Scope, int, error) {
	parent := 0
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--parent" {
			if i+1 >= len(args) {
				return convtools.Scope{}, 0, fmt.Errorf("falta el proceso después de --parent")
			}
			pid, err := strconv.Atoi(args[i+1])
			if err != nil || pid <= 0 {
				return convtools.Scope{}, 0, fmt.Errorf("proceso inválido: %q", args[i+1])
			}
			parent = pid
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	scope, err := parseScope(rest)
	return scope, parent, err
}

func parseScope(args []string) (convtools.Scope, error) {
	if len(args) == 0 {
		return convtools.Scope{Kind: convtools.All}, nil
	}
	if len(args) == 2 && strings.TrimSpace(args[1]) != "" {
		switch args[0] {
		case "--topic":
			return convtools.Scope{Kind: convtools.Topic, ID: args[1]}, nil
		case "--conversation":
			return convtools.Scope{Kind: convtools.Conversation, ID: args[1]}, nil
		}
	}
	return convtools.Scope{}, fmt.Errorf("uso: sonara chat [--topic id | --conversation id]")
}

func Run(assets fs.FS, icon []byte, args []string) error {
	scope, parent, err := parseArgs(args)
	if err != nil {
		return err
	}
	a := &App{state: State{Scope: scope}}
	a.parent.Store(int64(parent))
	var startup sync.Once
	return wails.Run(&options.App{
		Title: "Sonara · Consulta", Width: 560, Height: 760, MinWidth: 360, MinHeight: 400,
		// Opens pinned: the hint covers window managers that honour it, and
		// startup pins it in mango, which ignores the hint.
		AlwaysOnTop:      true,
		BackgroundColour: &options.RGBA{R: 24, G: 24, B: 24, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets}, Linux: &linux.Options{Icon: icon},
		Bind: []any{a}, OnShutdown: a.shutdown,
		OnDomReady: func(ctx context.Context) {
			startup.Do(func() { a.startup(ctx) })
			runtime.WindowExecJS(ctx, `window.__sonaraReady = true; window.dispatchEvent(new Event('sonara:ready'));`)
		},
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "sonara-chat", OnSecondInstanceLaunch: a.secondLaunch},
	})
}

func (a *App) startup(ctx context.Context) {
	go a.watchParent(ctx)
	a.onTop.Store(true)
	go a.pinOnOpen(ctx)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ctx = ctx
	base, err := os.UserConfigDir()
	if err == nil {
		a.db, err = storage.OpenExisting(filepath.Join(base, "sonara", "sonara.db"))
	}
	if err != nil {
		a.state.Error = err.Error()
		return
	}
	a.client = backend.NewWithUsage(func(e usage.Entry) {
		if err := a.db.RecordUsage(e); err != nil {
			log.Printf("consumo de consulta: %v", err)
		}
	})
	// Unlike the generic client defaults, the consultation window uses the saved keys only.
	_ = a.client.SetAPIKey(a.db.Setting(storage.SettingAPIKey))
	_ = a.client.SetDeepSeekKey(a.db.Setting(storage.SettingDeepSeekKey))
	if az, err := a.db.AzureOpenAISettings(); err == nil {
		_ = a.client.SetAzureOpenAIConfig(backend.AzureConfig{APIKey: az.APIKey, Endpoint: az.Endpoint, ChatDeployment: az.ChatDeployment, ChatAPIVersion: az.ChatAPIVersion})
	}
	if p, err := a.db.CapabilityProviders(); err == nil && p.Text != "" {
		_ = a.client.SetTextProvider(p.Text)
	}
	a.state.Provider = a.client.TextProvider()
	if err := a.applyScope(a.state.Scope); err != nil {
		_ = a.applyScope(convtools.Scope{Kind: convtools.All})
		a.state.Error = err.Error()
	}
}

// watchParent closes the consultation once the main window that opened it is
// gone, whether it was closed or crashed.
func (a *App) watchParent(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		if pid := int(a.parent.Load()); pid > 0 && !processAlive(pid) {
			log.Printf("consulta: la ventana principal (proceso %d) se cerró", pid)
			runtime.Quit(ctx)
			return
		}
	}
}

// processAlive also checks the executable, so a recycled PID that now belongs
// to something else does not keep the window open.
func processAlive(pid int) bool {
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return false
	}
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return false
	}
	self, err := os.Executable()
	if err != nil {
		return true
	}
	// Reinstalling replaces the binary under running processes, which Linux
	// then reports as "<path> (deleted)" for either side.
	return strings.TrimSuffix(exe, " (deleted)") == strings.TrimSuffix(self, " (deleted)")
}

func (a *App) shutdown(context.Context) {
	a.mu.Lock()
	a.invalidate()
	a.ctx = nil
	a.mu.Unlock()
	// Closing must not depend on a question that ignores cancellation.
	waited := make(chan struct{})
	go func() { a.wg.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(5 * time.Second):
		log.Printf("consulta: se cerró sin esperar una pregunta trabada")
	}
	if a.client != nil {
		a.client.Close()
	}
	if a.db != nil {
		a.db.Close()
	}
}

func (a *App) secondLaunch(data options.SecondInstanceData) {
	args := data.Args
	if len(args) > 0 && args[0] == "chat" {
		args = args[1:]
	}
	scope, parent, err := parseArgs(args)
	if parent > 0 {
		// Adopted by whichever main window asked last.
		a.parent.Store(int64(parent))
	}
	a.mu.Lock()
	ctx := a.ctx
	if ctx == nil && err == nil {
		a.state.Scope = scope
	}
	a.mu.Unlock()
	if ctx == nil {
		return
	}
	runtime.WindowUnminimise(ctx)
	runtime.WindowShow(ctx)
	if err == nil {
		_, err = a.SetContext(scope.Kind, scope.ID)
	}
	if err != nil {
		runtime.EventsEmit(ctx, "consult:error", err.Error())
	}
}

func (a *App) GetState() State { a.mu.Lock(); defer a.mu.Unlock(); return a.state }

func (a *App) ListProviders() []Provider {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.providers()
}

func (a *App) providers() []Provider {
	list := []Provider{{Name: "openai", Label: "OpenAI"}, {Name: "azure", Label: "Azure OpenAI"}, {Name: "deepseek", Label: "DeepSeek"}}
	for i := range list {
		list[i].Ready = a.client != nil && a.client.ProviderReady(list[i].Name)
	}
	return list
}

func (a *App) ListTopics() ([]storage.Topic, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.db == nil || a.db.Version() < 8 {
		return []storage.Topic{}, nil
	}
	return a.db.ConversationReader().Topics()
}

func (a *App) applyScope(scope convtools.Scope) error {
	if a.db == nil {
		return fmt.Errorf("la base de Sonara no está disponible")
	}
	reader := a.db.ConversationReader()
	var title string
	switch scope.Kind {
	case convtools.All:
		scope.ID = ""
		title = "Todas las conversaciones"
	case convtools.Topic:
		topic, err := reader.TopicByIDOrName(scope.ID)
		if err != nil {
			return err
		}
		scope.ID, title = topic.ID, topic.Name
	case convtools.Conversation:
		c, err := reader.GetConversation(scope.ID, 0, 1000)
		if err != nil {
			return err
		}
		title = c.Title
		if title == "" {
			title = "Conversación sin título"
		}
	default:
		return fmt.Errorf("contexto desconocido: %q", scope.Kind)
	}
	a.state.Scope, a.state.Title, a.state.Error = scope, title, ""
	return nil
}

func (a *App) SetContext(kind, id string) (State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.applyScope(convtools.Scope{Kind: kind, ID: id}); err != nil {
		return a.state, err
	}
	a.reset()
	return a.state, nil
}

func (a *App) SetProvider(name string) (State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.providers() {
		if p.Name == name && p.Ready {
			a.state.Provider = name
			return a.state, nil
		}
	}
	return a.state, fmt.Errorf("el proveedor %q no está disponible", name)
}

func (a *App) invalidate() {
	if a.active != nil {
		a.active.cancel()
		a.active = nil
	}
}
func (a *App) reset() {
	a.invalidate()
	a.history = nil
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "consult:reset", a.state)
	}
}

// pinOnOpen puts the new window on top in mango. If it never gets focus the
// button shows it unpinned, so one click pins it.
func (a *App) pinOnOpen(ctx context.Context) {
	if !winctl.Available() {
		return
	}
	if !a.overlay.PinWhenFocused(ctx, os.Getpid(), 5*time.Second) {
		a.onTop.Store(false)
		runtime.WindowSetAlwaysOnTop(ctx, false)
		runtime.EventsEmit(ctx, "consult:on-top", false)
	}
}

// AlwaysOnTop is whether the consultation is pinned above other windows.
func (a *App) AlwaysOnTop() bool { return a.onTop.Load() }

// ToggleAlwaysOnTop pins or unpins the consultation. Without mango the
// window hint, set by the frontend, already did it.
func (a *App) ToggleAlwaysOnTop() bool {
	if winctl.Available() && !a.overlay.Toggle() {
		return false
	}
	a.onTop.Store(!a.onTop.Load())
	return true
}

func (a *App) NewChat() { a.mu.Lock(); defer a.mu.Unlock(); a.reset() }

// Stop frees the window at once. The question's goroutine is cancelled and
// its late events are dropped, so a step that ignores cancellation (a hung
// query, a stalled stream) can never keep the chat stuck "in progress".
func (a *App) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		return
	}
	a.active.cancel()
	a.active = nil
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "consult:done", false)
	}
}

// questionTimeout bounds one question, tools and model rounds included.
const questionTimeout = 3 * time.Minute

func (a *App) Send(text string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("escribí una pregunta")
	}
	if a.active != nil {
		return fmt.Errorf("ya hay una respuesta en curso")
	}
	if a.ctx == nil || a.client == nil {
		return fmt.Errorf("la consulta no está disponible")
	}
	state := a.state
	ready := false
	for _, p := range a.providers() {
		if p.Name == state.Provider {
			ready = p.Ready
		}
	}
	if !ready {
		return fmt.Errorf("el proveedor %q no está configurado", state.Provider)
	}
	// No answer is worth waiting longer for; past this the window frees itself.
	ctx, cancel := context.WithTimeout(a.ctx, questionTimeout)
	q := &question{cancel: cancel}
	a.active = q
	history := a.history
	worker := agent{provider: a.client, reader: a.db.ConversationReader()}
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer cancel()
		emit := func(event string, data any) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.active == q && ctx.Err() == nil {
				runtime.EventsEmit(a.ctx, event, data)
			}
		}
		result, err := worker.ask(ctx, state.Provider, state.Scope, history, text, func(delta string) { emit("consult:delta", delta) }, func(t toolUse) { emit("consult:tool", queryEvent(t)) })
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.active != q {
			return
		}
		a.active = nil
		if err == nil {
			a.history = result.History
		}
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			runtime.EventsEmit(a.ctx, "consult:error", fmt.Sprintf("%s: la respuesta tardó más de %s y se canceló", state.Provider, questionTimeout))
		case err != nil && ctx.Err() == nil:
			runtime.EventsEmit(a.ctx, "consult:error", fmt.Sprintf("%s: %v", state.Provider, err))
		}
		runtime.EventsEmit(a.ctx, "consult:done", result.Incomplete)
	}()
	return nil
}

func (a *App) OpenConversation(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("falta el ID de la conversación")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "--open", id)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func queryEvent(t toolUse) QueryEvent {
	var args struct{ Query, Topic string }
	_ = json.Unmarshal(t.Arguments, &args)
	e := QueryEvent{Name: t.Name, Citations: []Citation{}}
	add := func(id, title string) {
		if id == "" {
			return
		}
		for _, c := range e.Citations {
			if c.ID == id {
				return
			}
		}
		e.Citations = append(e.Citations, Citation{ID: id, Title: title})
	}
	switch t.Name {
	case "list_topics":
		e.Summary = "Listé temas"
	case "list_conversations":
		e.Summary = "Listé conversaciones"
	case "search_conversations":
		e.Summary = fmt.Sprintf("Busqué %q", args.Query)
	case "get_topic_context":
		e.Summary = "Consulté un tema"
	case "get_conversation":
		var c storage.Conversation
		_ = json.Unmarshal(t.Result, &c)
		e.Summary = fmt.Sprintf("Leí %q", c.Title)
		add(c.ID, c.Title)
	}
	var entries struct {
		Topic         storage.Topic
		Conversations []Citation
		Results       []storage.SearchResult
	}
	_ = json.Unmarshal(t.Result, &entries)
	if entries.Topic.Name != "" {
		e.Summary = fmt.Sprintf("Consulté %q", entries.Topic.Name)
	}
	for _, c := range entries.Conversations {
		add(c.ID, c.Title)
	}
	for _, r := range entries.Results {
		add(r.ConversationID, r.Title)
	}
	return e
}
