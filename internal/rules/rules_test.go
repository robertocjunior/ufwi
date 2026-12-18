package rules

import (
	"context"
	"errors"
	"github.com/muesli/termenv"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/ufw"
)

func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// fakeBackend is an in-memory firewall.
type fakeBackend struct {
	mu         sync.Mutex
	st         ufw.Status
	docker     []ufw.PublishedPort
	ssh        ufw.SSHContext
	calls      []string
	failAdd    error
	failVerify error
	logs       []ufw.LogEntry
	store      *memStore
}

const numberedOut = `[ 1] 22/tcp                     ALLOW IN    Anywhere                   # ssh
[ 2] 80,443/tcp                 ALLOW IN    Anywhere
[ 3] 22/tcp (v6)                ALLOW IN    Anywhere (v6)              # ssh
[ 4] 80,443/tcp (v6)            ALLOW IN    Anywhere (v6)
`

func newFake() *fakeBackend {
	return &fakeBackend{
		st: ufw.Status{
			Active:  true,
			Logging: "on (low)",
			Default: ufw.Policy{Incoming: "deny", Outgoing: "allow", Routed: "disabled"},
			Rules:   ufw.ParseNumbered(numberedOut),
		},
		ssh: ufw.SSHContext{Ports: []int{22}, Client: netip.MustParseAddr("198.51.100.7"), Detected: true},
	}
}

func (f *fakeBackend) log(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

func (f *fakeBackend) Status(context.Context) (ufw.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.st
	st.Rules = append([]ufw.Rule(nil), f.st.Rules...)
	return st, nil
}

func (f *fakeBackend) renumber() {
	for i := range f.st.Rules {
		f.st.Rules[i].Num = i + 1
	}
}

func (f *fakeBackend) Add(_ context.Context, r ufw.NewRule) (string, error) {
	f.log("add " + strings.Join(r.Args(), " "))
	if f.failAdd != nil {
		return "", f.failAdd
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Rules = ufw.With(f.st.Rules, r.AsRule(), r.Position)
	f.renumber()
	return "Rule added", nil
}

func (f *fakeBackend) Delete(_ context.Context, r ufw.Rule) (string, error) {
	f.log("delete " + itoa(r.Num) + specSuffix(r))
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, o := range f.st.Rules {
		if o.Num == r.Num {
			f.st.Rules = ufw.Without(f.st.Rules, i)
			f.renumber()
			return "Rule deleted", nil
		}
	}
	return "", &ufw.Error{Msg: "Could not find rule"}
}

func (f *fakeBackend) Enable(context.Context) (string, error) {
	f.log("enable")
	f.mu.Lock()
	f.st.Active = true
	f.mu.Unlock()
	return "Firewall is active and enabled on system startup", nil
}

func (f *fakeBackend) Disable(context.Context) (string, error) {
	f.log("disable")
	f.mu.Lock()
	f.st.Active = false
	f.mu.Unlock()
	return "Firewall stopped and disabled on system startup", nil
}

func (f *fakeBackend) Reload(context.Context) (string, error) { f.log("reload"); return "", nil }

func (f *fakeBackend) DockerPorts(context.Context) ([]ufw.PublishedPort, error) { return f.docker, nil }

func (f *fakeBackend) SSH(context.Context) ufw.SSHContext { return f.ssh }

func (f *fakeBackend) Verify(_ context.Context, spec []string) error {
	f.log("verify " + strings.Join(spec, " "))
	return f.failVerify
}

func (f *fakeBackend) AddSpec(_ context.Context, spec []string, pos int) (string, error) {
	f.log("addspec " + itoa(pos) + " " + strings.Join(spec, " "))
	r := ufw.ParseAdded("ufw " + strings.Join(spec, " "))[0]
	r.Spec = nil
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Rules = ufw.With(f.st.Rules, r, pos)
	f.renumber()
	return "Rule inserted", nil
}

func (f *fakeBackend) SetLogging(_ context.Context, level string) (string, error) {
	f.log("logging " + level)
	f.mu.Lock()
	f.st.Logging = "on (" + level + ")"
	f.mu.Unlock()
	return "Logging enabled", nil
}

func (f *fakeBackend) Logs(context.Context) ([]ufw.LogEntry, string, error) {
	return f.logs, ufw.SourceJournal, nil
}

func specSuffix(r ufw.Rule) string {
	if len(r.Spec) == 0 {
		return ""
	}
	return " " + strings.Join(r.Spec, " ")
}

// memStore keeps the disabled rules in memory.
type memStore struct {
	mu   sync.Mutex
	list []config.DisabledRule
	fail error
}

func (s *memStore) Load() ([]config.DisabledRule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]config.DisabledRule(nil), s.list...), nil
}

func (s *memStore) Save(l []config.DisabledRule) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.list = append([]config.DisabledRule(nil), l...)
	return nil
}

// run executes cmd and feeds every resulting message back into m, like the
// Bubble Tea runtime (batch commands included). Quit stops the loop.
func run(t *testing.T, m Model, cmd tea.Cmd) (Model, bool) {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0; steps++ {
		if steps > 500 {
			t.Fatal("command loop did not settle")
		}
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		switch msg := msg.(type) {
		case nil:
			continue
		case tea.QuitMsg:
			return m, true
		case tea.BatchMsg:
			queue = append(queue, msg...)
			continue
		case OpenSettingsMsg, OpenUpdaterMsg:
			continue
		}
		var next tea.Cmd
		m, next = m.Update(msg)
		queue = append(queue, next)
	}
	return m, false
}

func setup(t *testing.T, f *fakeBackend, w, h int) Model {
	t.Helper()
	orig := config.Get()
	t.Cleanup(func() { config.Set(orig); i18n.SetLanguage("en") })
	config.Set(config.Defaults())
	i18n.SetLanguage("en")
	if f.store == nil {
		f.store = &memStore{}
	}
	m := New(f, f.store)
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m, _ = run(t, m, m.Init())
	if !m.loaded {
		t.Fatalf("not loaded: %q", m.loadErr)
	}
	return m
}

func key(t *testing.T, m Model, k string) Model {
	t.Helper()
	var msg tea.KeyMsg
	switch k {
	case "up":
		msg = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "delete":
		msg = tea.KeyMsg{Type: tea.KeyDelete}
	case "backspace":
		msg = tea.KeyMsg{Type: tea.KeyBackspace}
	case "ctrl+s":
		msg = tea.KeyMsg{Type: tea.KeyCtrlS}
	case "ctrl+u":
		msg = tea.KeyMsg{Type: tea.KeyCtrlU}
	case "f2":
		msg = tea.KeyMsg{Type: tea.KeyF2}
	case "space":
		msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case "alt+1":
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1"), Alt: true}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	m, cmd := m.Update(msg)
	m, _ = run(t, m, cmd)
	return m
}

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	return key(t, m, s) // a paste arrives as one KeyRunes message
}

// screen renders like the program and waits for the zones to register.
func screen(m Model) string {
	v := zone.Scan(m.View())
	time.Sleep(40 * time.Millisecond)
	return v
}

func click(t *testing.T, m Model, id string, right bool) Model {
	t.Helper()
	screen(m)
	z := zone.Get(id)
	if z.IsZero() {
		t.Fatalf("zone %q not registered", id)
	}
	e := tea.MouseMsg{X: z.StartX, Y: z.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease}
	if right {
		e.Button, e.Action = tea.MouseButtonRight, tea.MouseActionPress
	}
	m, cmd := m.Update(e)
	m, _ = run(t, m, cmd)
	return m
}

func checkSize(t *testing.T, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if len(lines) > h {
		t.Errorf("%dx%d: %d lines", w, h, len(lines))
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("%dx%d: line %d is %d wide: %q", w, h, i, lw, ansi.Strip(l))
		}
	}
}

func TestLoadsAndRendersState(t *testing.T) {
	f := newFake()
	m := setup(t, f, 100, 20)
	v := ansi.Strip(screen(m))
	for _, want := range []string{"ufwi", "Active", "In: deny", "Out: allow", "22/tcp", "ALLOW IN", "ssh", "4 rules", "+ New rule"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q in:\n%s", want, v)
		}
	}
	checkSize(t, screen(m), 100, 20)
}

func TestFitsEverySize(t *testing.T) {
	f := newFake()
	f.docker = []ufw.PublishedPort{{Container: "db", HostIP: "0.0.0.0", HostPort: "5432", Target: "5432/tcp"}}
	for _, sz := range [][2]int{{40, 10}, {60, 12}, {80, 24}, {120, 40}, {200, 50}} {
		m := setup(t, f, sz[0], sz[1])
		m = m.SetUpdateAvailable("v9.9.9")
		checkSize(t, screen(m), sz[0], sz[1])
		for _, open := range []string{"enter", "n", "p", "?", "e", "delete"} {
			mm := key(t, m, open)
			checkSize(t, screen(mm), sz[0], sz[1])
		}
	}
}

func TestDeleteRemovesTwinAndAsks(t *testing.T) {
	f := newFake()
	m := setup(t, f, 100, 24)
	m = key(t, m, "down") // 80,443/tcp
	m = key(t, m, "delete")
	if m.confirm == nil || m.confirm.danger {
		t.Fatal("delete should ask (no SSH risk)")
	}
	if !strings.Contains(ansi.Strip(screen(m)), "IPv6 copy (#4)") {
		t.Error("twin should be announced")
	}
	m = key(t, m, "enter") // Cancel is focused
	if len(f.calls) != 0 {
		t.Fatalf("cancel must not run anything: %v", f.calls)
	}
	m = key(t, m, "delete")
	m = key(t, m, "y")
	if strings.Join(f.calls, ",") != "delete 4,delete 2" {
		t.Fatalf("calls = %v (highest number first)", f.calls)
	}
	if len(m.Status().Rules) != 2 {
		t.Fatalf("rules after delete: %d", len(m.Status().Rules))
	}
}

func TestDeleteSSHRuleWarns(t *testing.T) {
	f := newFake()
	m := setup(t, f, 100, 24)
	m = key(t, m, "delete") // 22/tcp
	if m.confirm == nil || !m.confirm.danger {
		t.Fatal("removing the only SSH rule must warn")
	}
	if !strings.Contains(ansi.Strip(screen(m)), "lose access") {
		t.Error("warning text missing")
	}
	// guard off: plain confirmation
	c := config.Defaults()
	c.SSHGuard = false
	config.Set(c)
	m = key(t, m, "esc")
	m = key(t, m, "delete")
	if m.confirm == nil || m.confirm.danger {
		t.Fatal("guard disabled: no danger")
	}
}

func TestAddRuleForm(t *testing.T) {
	f := newFake()
	m := setup(t, f, 100, 30)
	m = key(t, m, "n")
	if m.form == nil || m.form.focus != fPort {
		t.Fatal("form should open on the port field")
	}
	m = typeText(t, m, "80,443")
	m = key(t, m, "down") // protocol
	m = key(t, m, "right")
	m = key(t, m, "right") // tcp → udp → any
	m = key(t, m, "ctrl+s")
	if m.form == nil || !strings.Contains(m.form.err, "need TCP or UDP") {
		t.Fatalf("lists without protocol must be refused: %+v", m.form)
	}
	m = key(t, m, "right") // any → tcp
	m = key(t, m, "down")  // from
	m = key(t, m, "ctrl+u")
	m = typeText(t, m, "203.0.113.0/24")
	m = key(t, m, "down") // to
	m = key(t, m, "down") // comment
	m = typeText(t, m, "office")
	m = key(t, m, "ctrl+s")
	if m.form != nil {
		t.Fatalf("form should close: %q", m.form.err)
	}
	want := "add allow in proto tcp from 203.0.113.0/24 to any port 80,443 comment office"
	if len(f.calls) != 1 || f.calls[0] != want {
		t.Fatalf("calls = %v", f.calls)
	}
	if !strings.Contains(m.msg, "Rule added") {
		t.Errorf("msg = %q", m.msg)
	}
}

func TestAddDenySSHWarnsAndPresets(t *testing.T) {
	f := newFake()
	m := setup(t, f, 100, 30)
	m = key(t, m, "1") // no-op on the table
	m = key(t, m, "i") // insert above rule 1
	if m.form == nil || m.form.position != 1 {
		t.Fatal("insert should open the form at position 1")
	}
	m = key(t, m, "alt+1") // SSH preset
	if m.form.text[fPort] != "22" {
		t.Fatalf("preset port = %q", m.form.text[fPort])
	}
	m.form.action = 1 // deny
	m = key(t, m, "ctrl+s")
	if m.confirm == nil || !m.confirm.danger {
		t.Fatal("deny 22 above the allow must warn")
	}
	m = key(t, m, "y")
	if len(f.calls) != 1 || !strings.HasPrefix(f.calls[0], "add insert 1 deny in proto tcp") {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestEnableDisable(t *testing.T) {
	f := newFake()
	m := setup(t, f, 100, 24)
	m = key(t, m, "e")
	if m.confirm == nil || m.confirm.danger {
		t.Fatal("disable asks without danger")
	}
	m = key(t, m, "y")
	if m.Status().Active {
		t.Fatal("should be inactive")
	}
	// remove every rule, then enabling must warn
	f.st.Rules = nil
	m, _ = run(t, m, m.Init())
	m = key(t, m, "e")
	if m.confirm == nil || !m.confirm.danger {
		t.Fatal("enabling without an SSH rule must warn")
	}
	m = key(t, m, "y")
	if !m.Status().Active || f.calls[len(f.calls)-1] != "enable" {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestMouse(t *testing.T) {
	f := newFake()
	m := setup(t, f, 120, 24)
	m = click(t, m, m.rowID(2), false)
	if m.cursor != 2 {
		t.Fatalf("click selects: %d", m.cursor)
	}
	m = click(t, m, m.rowID(2), false) // double click
	if m.details == nil || *m.details != 2 {
		t.Fatal("double click opens details")
	}
	m = click(t, m, m.id("dt:close"), false)
	if m.details != nil {
		t.Fatal("close button")
	}
	m = click(t, m, m.rowID(1), true)
	if m.menu == nil || m.cursor != 1 {
		t.Fatal("right click opens the menu")
	}
	m = click(t, m, m.menuItemID(3), false) // Remove
	if m.confirm == nil {
		t.Fatal("menu Remove asks")
	}
	m = click(t, m, m.id("cf:no"), false)
	m = click(t, m, m.toolID("new"), false)
	if m.form == nil {
		t.Fatal("toolbar New opens the form")
	}
	m = click(t, m, m.id("fp:web"), false)
	if m.form.text[fPort] != "80,443" {
		t.Fatal("web preset")
	}
	m = click(t, m, m.formFieldID(fCancel), false)
	if m.form != nil {
		t.Fatal("cancel closes the form")
	}
	// app dropdown: Settings, Help, Updates, Quit
	m = click(t, m, m.appMenuBtnID(), false)
	if !m.appMenuOpen() || len(m.menu.items) != 8 {
		t.Fatal("app menu opens")
	}
	checkSize(t, screen(m), 120, 24)
	m = click(t, m, m.appMenuBtnID(), false)
	if m.menu != nil {
		t.Fatal("button closes its dropdown")
	}
	m = click(t, m, m.appMenuBtnID(), false)
	m, quit := run(t, click(t, m, m.menuItemID(4), false), nil) // Help
	if quit || !m.helpOpen {
		t.Fatal("help item opens help")
	}
	m = key(t, m, "esc")
	m = key(t, m, "f10")
	screen(m)
	z := zone.Get(m.menuItemID(7))
	_, cmd := m.Update(tea.MouseMsg{X: z.StartX, Y: z.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if _, quit = run(t, m, cmd); !quit {
		t.Fatal("quit item quits")
	}
}

func TestDockerBar(t *testing.T) {
	f := newFake()
	f.docker = []ufw.PublishedPort{{Container: "db", HostIP: "::", HostPort: "5432", Target: "5432/tcp"}}
	m := setup(t, f, 100, 24)
	if !strings.Contains(ansi.Strip(screen(m)), "Docker publishes 1 port") {
		t.Fatal("docker bar missing")
	}
	m = click(t, m, m.dockerBarID(), false)
	if !m.dockerOpen || !strings.Contains(ansi.Strip(screen(m)), "[::]:5432 → 5432/tcp") {
		t.Fatal("docker dialog")
	}
	c := config.Defaults()
	c.DockerCheck = false
	config.Set(c)
	m, _ = m.ApplyConfig(c)
	if len(m.docker) != 0 {
		t.Fatal("docker check disabled")
	}
}

func TestSanitizesUntrustedText(t *testing.T) {
	f := newFake()
	f.st.Rules[0].Comment = "evil\x1b]0;pwned\x07\u202e"
	m := setup(t, f, 100, 24)
	v := screen(m)
	for _, bad := range []string{"\x1b]0", "\x07", "\u202e"} {
		if strings.Contains(v, bad) {
			t.Fatalf("leaked %q", bad)
		}
	}
	m = key(t, m, "enter")
	if strings.Contains(screen(m), "\x1b]0") {
		t.Fatal("details leaked an escape")
	}
}

func TestBusyBlocksSecondOperation(t *testing.T) {
	f := newFake()
	m := setup(t, f, 100, 24)
	m.busy = "x"
	m, cmd := m.runOp("y", func(context.Context) (string, error) { return "", nil })
	if cmd != nil || !strings.Contains(m.msg, "Another operation") {
		t.Fatal("second operation must be refused")
	}
}

func TestInactiveRulesHaveNoNumbers(t *testing.T) {
	f := newFake()
	f.st.Active = false
	f.st.Rules = ufw.ParseAdded("ufw allow 22/tcp\nufw allow 80\n")
	m := setup(t, f, 100, 24)
	m = key(t, m, "i")
	if m.form != nil || !strings.Contains(m.msg, "only be inserted") {
		t.Fatal("insert needs an active firewall")
	}
	if !strings.Contains(ansi.Strip(screen(m)), "Inactive") {
		t.Fatal("badge")
	}
}

func TestQuit(t *testing.T) {
	m := setup(t, newFake(), 80, 24)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if _, quit := run(t, m, cmd); !quit {
		t.Fatal("q quits")
	}
	_ = lipgloss.Width
}

func TestDisableAndEnableRule(t *testing.T) {
	f := newFake()
	m := setup(t, f, 110, 24)
	m = key(t, m, "down") // 80,443/tcp (twin #4)
	m = key(t, m, "space")
	if m.confirm == nil || m.confirm.danger {
		t.Fatal("disable asks, no SSH risk")
	}
	m = key(t, m, "y")
	want := []string{
		"verify allow in proto tcp from any to any port 80,443",
		"delete 4", "delete 2",
	}
	if strings.Join(f.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %q", f.calls)
	}
	if len(m.disabled) != 1 || m.disabled[0].Position != 2 || len(m.Status().Rules) != 2 {
		t.Fatalf("disabled = %+v rules = %d", m.disabled, len(m.Status().Rules))
	}
	v := ansi.Strip(screen(m))
	for _, s := range []string{"off", "disabled", "1 off", "2 rules · 1 disabled"} {
		if !strings.Contains(v, s) {
			t.Errorf("missing %q:\n%s", s, v)
		}
	}
	// the disabled row is the last one; space enables it back at position 2
	m = key(t, m, "end")
	f.calls = nil
	m = key(t, m, "space")
	if len(f.calls) != 1 || f.calls[0] != "addspec 2 allow in proto tcp from any to any port 80,443" {
		t.Fatalf("calls = %q", f.calls)
	}
	if len(m.disabled) != 0 || len(m.Status().Rules) != 3 || m.Status().Rules[1].To != "80,443/tcp" {
		t.Fatalf("after enable: %+v", m.Status().Rules)
	}
}

func TestDisableFailsSafely(t *testing.T) {
	f := newFake()
	f.failVerify = ufw.ErrNotSame
	m := setup(t, f, 110, 24)
	m = key(t, m, "down")
	m = key(t, m, "space")
	m = key(t, m, "y")
	if len(f.calls) != 1 || !m.msgErr || len(f.store.list) != 0 {
		t.Fatalf("a failed check must change nothing: calls=%q msg=%q", f.calls, m.msg)
	}
	// store write failure: nothing deleted
	f.failVerify = nil
	f.store.fail = errors.New("disk full")
	f.calls = nil
	m = key(t, m, "space")
	m = key(t, m, "y")
	for _, c := range f.calls {
		if strings.HasPrefix(c, "delete") {
			t.Fatalf("rule deleted although it could not be saved: %q", f.calls)
		}
	}
}

func TestDisableSSHRuleWarnsAndForget(t *testing.T) {
	f := newFake()
	m := setup(t, f, 110, 24)
	m = key(t, m, "space") // 22/tcp
	if m.confirm == nil || !m.confirm.danger {
		t.Fatal("disabling the SSH rule must warn")
	}
	m = key(t, m, "esc")
	f.store.list = []config.DisabledRule{{Spec: []string{"deny", "in", "from", "any", "to", "any", "port", "22"}, Position: 1, To: "22", Action: "DENY", Direction: "IN", From: "Anywhere"}}
	m, _ = run(t, m, m.Init())
	m = key(t, m, "end")
	m = key(t, m, "space") // enabling a deny 22 at the top must warn
	if m.confirm == nil || !m.confirm.danger {
		t.Fatal("enabling a rule that blocks SSH must warn")
	}
	m = key(t, m, "esc")
	m = key(t, m, "delete")
	if m.confirm == nil {
		t.Fatal("forget asks")
	}
	m = key(t, m, "y")
	if len(f.store.list) != 0 || len(m.disabled) != 0 {
		t.Fatal("forget removes the entry")
	}
}

func TestLogsTab(t *testing.T) {
	f := newFake()
	f.logs = []ufw.LogEntry{
		{Time: "2026-12-17T10:00:01-0300", Action: "BLOCK", In: "eth0", Src: "203.0.113.9", Dst: "10.0.0.2", Proto: "TCP", SPort: "5000", DPort: "3306"},
		{Time: "2026-12-17T10:00:00-0300", Action: "ALLOW", In: "eth0", Src: "198.51.100.7", Dst: "10.0.0.2", Proto: "TCP", SPort: "5001", DPort: "22"},
	}
	m := setup(t, f, 120, 24)
	m = key(t, m, "2")
	if m.tab != tabLogs || !m.logs.loaded {
		t.Fatal("tab 2 loads the logs")
	}
	v := ansi.Strip(screen(m))
	for _, s := range []string{"Logs", "BLOCK", "203.0.113.9:5000", "10.0.0.2:3306", "2 entries", "kernel journal"} {
		if !strings.Contains(v, s) {
			t.Errorf("missing %q:\n%s", s, v)
		}
	}
	checkSize(t, screen(m), 120, 24)
	m = key(t, m, "f") // blocked only
	if len(m.logs.visible()) != 1 {
		t.Fatal("filter")
	}
	m = key(t, m, "enter")
	if m.logs.details == nil {
		t.Fatal("details")
	}
	checkSize(t, screen(m), 120, 24)
	m = key(t, m, "a") // allow 3306 from the source
	if m.form == nil || m.form.text[fPort] != "3306" || m.form.text[fFrom] != "203.0.113.9" || actions[m.form.action] != "allow" {
		t.Fatalf("form from log: %+v", m.form)
	}
	m = key(t, m, "esc")
	m = key(t, m, "b")
	if m.form == nil || actions[m.form.action] != "deny" || m.form.text[fPort] != "" {
		t.Fatalf("block form: %+v", m.form)
	}
	m = key(t, m, "esc")
	// logging off: L turns it on
	f.st.Logging = "off"
	m, _ = run(t, m, m.Init())
	m = key(t, m, "L")
	if f.calls[len(f.calls)-1] != "logging low" {
		t.Fatalf("calls = %q", f.calls)
	}
	m = key(t, m, "tab")
	if m.tab != tabRules {
		t.Fatal("tab cycles back")
	}
	// mouse: clicking the Logs tab
	m = click(t, m, m.tabID(tabLogs), false)
	if m.tab != tabLogs {
		t.Fatal("click tab")
	}
	m = key(t, m, "f")
	m = key(t, m, "f") // back to all
	m = click(t, m, m.logRowID(1), false)
	if m.logs.cursor != 1 {
		t.Fatal("click log row")
	}
}

func TestLiveRefresh(t *testing.T) {
	f := newFake()
	m := setup(t, f, 100, 24)
	m = key(t, m, "2")
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	if !m.logs.live || cmd == nil {
		t.Fatal("live on schedules a tick")
	}
	before := m.logs.loadID
	m, _ = m.Update(liveTickMsg{id: m.logs.liveID})
	if m.logs.loadID == before {
		t.Fatal("tick reloads")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	m2, cmd := m.Update(liveTickMsg{id: m.logs.liveID - 1})
	if cmd != nil || m2.logs.loadID != m.logs.loadID {
		t.Fatal("stale tick ignored after live off")
	}
}

func TestDetailsShowActionWithoutEscapes(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256) // tests run without a terminal: force colors
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
	m := setup(t, newFake(), 100, 24)
	m = key(t, m, "enter")
	v := ansi.Strip(screen(m))
	if strings.Contains(v, "[0m") || strings.Contains(v, "38;5") || !strings.Contains(v, "ALLOW") {
		t.Fatalf("escape codes shown as text:\n%s", v)
	}
}

func useDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prev := workDir
	workDir = func() (string, error) { return dir, nil }
	t.Cleanup(func() { workDir = prev })
	return dir
}


func TestExportRules(t *testing.T) {
	dir := useDir(t)
	f := newFake()
	m := setup(t, f, 120, 30)
	m = key(t, m, "ctrl+e")
	if m.pick == nil || !m.pick.export || len(m.pick.items) != 2 {
		t.Fatalf("export list without IPv6 copies: %+v", m.pick)
	}
	checkSize(t, screen(m), 120, 30)
	m = key(t, m, "enter")
	if m.files != nil || !m.msgErr {
		t.Fatal("nothing checked: Next must refuse")
	}
	m = key(t, m, "down")
	m = key(t, m, "space") // only 80,443
	if got := m.pick.selected(); len(got) != 1 || got[0][len(got[0])-1] != "80,443" {
		t.Fatalf("selected %q", got)
	}
	m = key(t, m, "enter")
	if m.files == nil || !m.files.save || m.files.dir != dir || !strings.HasSuffix(m.files.name, ".ufw") {
		t.Fatalf("save dialog: %+v", m.files)
	}
	checkSize(t, screen(m), 120, 30)
	m = key(t, m, "esc")
	if m.pick == nil || len(m.pick.selected()) != 1 {
		t.Fatal("cancel returns to the list, selection kept")
	}
	m = key(t, m, "enter")
	m = key(t, m, "ctrl+u")
	m = typeText(t, m, "web")
	m = key(t, m, "enter")
	b, err := os.ReadFile(filepath.Join(dir, "web.ufw"))
	if err != nil || !strings.Contains(string(b), "\nallow in proto tcp from any to any port 80,443\n") || !strings.HasPrefix(string(b), "# ufwi rules") {
		t.Fatalf("file: %q %v", b, err)
	}
	if m.files != nil || m.pick != nil || m.msgErr {
		t.Fatalf("done: %q", m.msg)
	}
	// export again to the same name: asks before replacing
	m = key(t, m, "ctrl+e")
	m = key(t, m, "a")
	m = key(t, m, "enter")
	m = key(t, m, "ctrl+u")
	m = typeText(t, m, "web")
	m = key(t, m, "enter")
	if m.confirm == nil {
		t.Fatal("overwrite must ask")
	}
	m = key(t, m, "y")
	if b, _ := os.ReadFile(filepath.Join(dir, "web.ufw")); !strings.Contains(string(b), "port 22 comment 'ssh'") {
		t.Fatalf("replaced file: %s", b)
	}
}

func TestImportRules(t *testing.T) {
	dir := useDir(t)
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	text := "# mine\nallow in proto tcp from any to any port 8080\nsudo ufw deny from 198.51.100.7\ninsert 1 allow 22\n"
	os.WriteFile(filepath.Join(dir, "sub", "in.ufw"), []byte(text), 0o600)
	f := newFake()
	m := setup(t, f, 120, 30)
	m = key(t, m, "ctrl+o")
	if m.files == nil || m.files.save {
		t.Fatal("open dialog")
	}
	checkSize(t, screen(m), 120, 30)
	// double-click the folder, then the file
	m = click(t, m, m.fileRowID(1), false) // 0 is ".."
	m = click(t, m, m.fileRowID(1), false)
	if m.files == nil || m.files.dir != filepath.Join(dir, "sub") {
		t.Fatalf("enter folder: %+v", m.files)
	}
	m = key(t, m, "down")
	m = key(t, m, "enter")
	if m.pick == nil || m.pick.export || len(m.pick.items) != 3 || len(m.pick.selected()) != 2 {
		t.Fatalf("import list: %+v", m.pick)
	}
	v := ansi.Strip(screen(m))
	if !strings.Contains(v, "[-]") || !strings.Contains(v, "2 of 2 selected") {
		t.Errorf("list:\n%s", v)
	}
	m = key(t, m, "enter")
	if m.confirm == nil {
		t.Fatal("import asks")
	}
	f.calls = nil
	m = key(t, m, "y")
	want := "addspec 0 allow in proto tcp from any to any port 8080|addspec 0 deny from 198.51.100.7"
	if strings.Join(f.calls, "|") != want {
		t.Fatalf("calls %q", f.calls)
	}
	if !strings.Contains(m.msg, "2 added") {
		t.Errorf("msg %q", m.msg)
	}
	// crumbs: clicking "/" goes to the root
	m = key(t, m, "ctrl+o")
	m = click(t, m, m.fileCrumbID(0), false)
	if m.files.dir != "/" {
		t.Fatalf("crumb: %q", m.files.dir)
	}
	m = key(t, m, "esc")
	if m.files != nil {
		t.Fatal("esc closes")
	}
}

func TestImportRefusesBinary(t *testing.T) {
	dir := useDir(t)
	os.WriteFile(filepath.Join(dir, "x.ufw"), []byte("allow 22\x00"), 0o600)
	m := setup(t, newFake(), 100, 24)
	m = key(t, m, "ctrl+o")
	m = typeText(t, m, "x.ufw")
	m = key(t, m, "enter")
	if m.pick != nil || !m.msgErr {
		t.Fatalf("binary file accepted: %q", m.msg)
	}
}
