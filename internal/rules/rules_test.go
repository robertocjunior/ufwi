package rules

import (
	"context"
	"errors"
	"net/netip"
	"os"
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
	mu      sync.Mutex
	st      ufw.Status
	docker  []ufw.PublishedPort
	ssh     ufw.SSHContext
	ranges  []netip.Prefix
	calls   []string
	failAdd error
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
	f.log("delete " + itoa(r.Num))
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

func (f *fakeBackend) CloudflareRanges(context.Context) ([]netip.Prefix, error) {
	if f.ranges == nil {
		return nil, errors.New("offline")
	}
	return f.ranges, nil
}

func (f *fakeBackend) SSH(context.Context) ufw.SSHContext { return f.ssh }

func itoa(n int) string { return strings.TrimSpace(strings.Repeat(" ", 0) + fmtInt(n)) }

func fmtInt(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	if neg {
		s = "-" + s
	}
	return s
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
	m := New(f)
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
		for _, open := range []string{"enter", "n", "c", "p", "?", "e", "delete"} {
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

func TestCloudflare(t *testing.T) {
	f := newFake()
	f.ranges = []netip.Prefix{netip.MustParsePrefix("173.245.48.0/20"), netip.MustParsePrefix("2400:cb00::/32")}
	m := setup(t, f, 100, 30)
	m = key(t, m, "c")
	if m.cf == nil || m.cf.ports != "80,443" {
		t.Fatal("cloudflare dialog")
	}
	m = key(t, m, "ctrl+s")
	if len(f.calls) != 2 || !strings.Contains(f.calls[1], "from 2400:cb00::/32 to any port 80,443 comment cloudflare") {
		t.Fatalf("calls = %v", f.calls)
	}
	if !strings.Contains(m.msg, "2 of 2") || m.busy != "" {
		t.Fatalf("msg = %q busy = %q", m.msg, m.busy)
	}
	// offline: error, nothing added
	f2 := newFake()
	m = setup(t, f2, 100, 30)
	m = key(t, m, "c")
	m = key(t, m, "ctrl+s")
	if !m.msgErr || len(f2.calls) != 0 {
		t.Fatalf("offline: %q %v", m.msg, f2.calls)
	}
	// invalid ports stay in the dialog
	m = key(t, m, "c")
	m = key(t, m, "ctrl+u")
	m = typeText(t, m, "80;rm")
	m = key(t, m, "ctrl+s")
	if m.cf == nil || m.cf.err == "" {
		t.Fatal("invalid ports must be refused")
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
	m = click(t, m, m.menuItemID(2), false) // Remove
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
	_, quit := run(t, click(t, m, m.toolID("help"), false), nil)
	if quit {
		t.Fatal("help must not quit")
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
