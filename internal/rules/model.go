// Package rules is ufwi's main screen: the firewall state, the rule table and
// the dialogs that change them. It follows Bubble Tea's Elm architecture
// (Model → Update → View); clickable areas use bubblezone.
package rules

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/ufwi/internal/config"
	"github.com/robertocjunior/ufwi/internal/i18n"
	"github.com/robertocjunior/ufwi/internal/rulefile"
	"github.com/robertocjunior/ufwi/internal/ufw"
)

// Backend is what the screen needs from the system (replaced in tests).
type Backend interface {
	Status(ctx context.Context) (ufw.Status, error)
	Add(ctx context.Context, r ufw.NewRule) (string, error)
	Delete(ctx context.Context, r ufw.Rule) (string, error)
	Enable(ctx context.Context) (string, error)
	Disable(ctx context.Context) (string, error)
	Reload(ctx context.Context) (string, error)
	DockerPorts(ctx context.Context) ([]ufw.PublishedPort, error)
	Verify(ctx context.Context, spec []string) error
	AddSpec(ctx context.Context, spec []string, position int) (string, error)
	SetLogging(ctx context.Context, level string) (string, error)
	Logs(ctx context.Context) ([]ufw.LogEntry, string, error)
	SSH(ctx context.Context) ufw.SSHContext
}

// Layout limits.
const (
	minWidth  = 40
	minHeight = 10
)

// Messages for the root model.
type (
	// OpenSettingsMsg asks the host to open the settings panel.
	OpenSettingsMsg struct{}
	// OpenUpdaterMsg asks the host to open the updater (UseCached: reuse the
	// release found by the background check).
	OpenUpdaterMsg struct{ UseCached bool }
)

// Internal messages.
type (
	statusMsg struct {
		id       int
		st       ufw.Status
		err      error
		docker   []ufw.PublishedPort
		ssh      *ufw.SSHContext
		disabled []config.DisabledRule
		storeErr error
	}
	opDoneMsg struct {
		id  int
		out string
		err error
	}
)

// now is the clock (replaced in tests).
var now = time.Now

// Model is the main screen. It is a value type: methods return an updated
// copy, and state held through pointers is copied before mutation.
type Model struct {
	prefix  string
	backend Backend
	store   Store
	tab     int
	logs    logState
	pick    *pickState
	files   *fileDialog
	lastDir string

	width, height int

	st      ufw.Status
	loaded  bool
	loading bool
	loadID  int
	loadErr string
	ssh     ufw.SSHContext
	sshDone bool
	docker  []ufw.PublishedPort

	disabled []config.DisabledRule

	cursor, offset int

	msg    string
	msgErr bool

	busy   string // label of the running operation ("" = idle)
	opID   int
	cancel context.CancelFunc

	updateTag string

	lastClick    time.Time
	lastClickRow int

	confirm    *confirmState
	form       *ruleForm
	details    *int // index of the rule shown
	dockerOpen bool
	helpOpen   bool
	menu       *ctxMenu
}

// New creates the screen using backend; store keeps the disabled rules.
func New(backend Backend, store Store) Model {
	return Model{
		prefix:       zone.NewPrefix(),
		backend:      backend,
		store:        store,
		width:        80,
		height:       24,
		loading:      true,
		lastClickRow: -1,
	}
}

// Init implements tea.Model. It cannot change the model, so the first read
// uses the initial loadID.
func (m Model) Init() tea.Cmd {
	return m.loadCmd(m.loadID, true)
}

// SetUpdateAvailable shows (tag != "") or hides the update badge.
func (m Model) SetUpdateAvailable(tag string) Model {
	m.updateTag = tag
	return m
}

// ApplyConfig applies saved settings (the root model calls it).
func (m Model) ApplyConfig(c config.Config) (Model, tea.Cmd) {
	if !c.DockerCheck {
		m.docker = nil
		return m, nil
	}
	return m.reload()
}

// Status returns the last firewall state read (for tests and the host).
func (m Model) Status() ufw.Status { return m.st }

func (m Model) loadCmd(id int, withSSH bool) tea.Cmd {
	b, store := m.backend, m.store
	docker := config.Get().DockerCheck
	return func() tea.Msg {
		ctx := context.Background()
		st, err := b.Status(ctx)
		msg := statusMsg{id: id, st: st, err: err}
		if store != nil {
			msg.disabled, msg.storeErr = store.Load()
		}
		if docker {
			msg.docker, _ = b.DockerPorts(ctx)
		}
		if withSSH {
			s := b.SSH(ctx)
			msg.ssh = &s
		}
		return msg
	}
}

// reload starts reading the state again.
func (m Model) reload() (Model, tea.Cmd) {
	m.loadID++
	m.loading = true
	return m, m.loadCmd(m.loadID, !m.sshDone)
}

func (m Model) layoutW() int { return max(m.width, minWidth) }
func (m Model) layoutH() int { return max(m.height, minHeight) }

// rowsH is the number of table rows on screen.
func (m Model) rowsH() int {
	h := m.layoutH() - 5 // top bar, tabs, toolbar, table header, status line
	if len(m.docker) > 0 {
		h--
	}
	return max(h, 1)
}

func (m Model) rules() []ufw.Rule { return m.st.Rules }

func (m Model) clamp() Model {
	n := m.nRows()
	if m.cursor >= n {
		m.cursor = n - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	h := m.rowsH()
	if m.offset > m.cursor {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
	if m.offset > max(n-h, 0) {
		m.offset = max(n-h, 0)
	}
	if m.offset < 0 {
		m.offset = 0
	}
	return m
}

func (m Model) setMsg(s string, isErr bool) Model {
	m.msg, m.msgErr = s, isErr
	return m
}

// errText translates validation errors and formats the others.
func errText(err error) string {
	switch {
	case errors.Is(err, ufw.ErrNotInstalled):
		return i18n.T("rules.err_not_installed")
	case errors.Is(err, context.Canceled):
		return i18n.T("rules.canceled")
	}
	var ue *ufw.Error
	if errors.As(err, &ue) {
		return i18n.T("rules.ufw_error", "error", ue.Error())
	}
	for _, e := range []error{ufw.ErrAction, ufw.ErrDirection, ufw.ErrProto, ufw.ErrPort, ufw.ErrPortProto,
		ufw.ErrAddress, ufw.ErrFamily, ufw.ErrComment, ufw.ErrPosition, ufw.ErrLimitInOnly,
		ufw.ErrRoute, ufw.ErrRebuild, ufw.ErrNotSame, ufw.ErrNoLog, ErrV6Only,
		rulefile.ErrTooLarge, rulefile.ErrNotRegular, rulefile.ErrNotText, rulefile.ErrBadLine} {
		if errors.Is(err, e) {
			return i18n.T(e.Error(), "max", ufw.MaxCommentLen)
		}
	}
	return err.Error()
}

// runOp runs f in the background with label shown in the status line; when
// it ends, the state is read again.
func (m Model) runOp(label string, f func(ctx context.Context) (string, error)) (Model, tea.Cmd) {
	if m.busy != "" {
		return m.setMsg(i18n.T("rules.busy"), false), nil
	}
	m.opID++
	id := m.opID
	ctx, cancel := context.WithCancel(context.Background())
	m.busy, m.cancel = label, cancel
	m.msg = ""
	return m, func() tea.Msg {
		defer cancel()
		out, err := f(ctx)
		return opDoneMsg{id: id, out: out, err: err}
	}
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m.clamp(), nil

	case statusMsg:
		if msg.id != m.loadID {
			return m, nil // stale
		}
		m.loading = false
		if msg.ssh != nil {
			m.ssh, m.sshDone = *msg.ssh, true
		}
		if msg.err != nil {
			m.loadErr = errText(msg.err)
			return m.clamp(), nil
		}
		m.loadErr = ""
		m.st, m.loaded, m.docker = msg.st, true, msg.docker
		if msg.storeErr == nil {
			m.disabled = msg.disabled
		} else if m.msg == "" {
			m = m.setMsg(i18n.T("disable.store_failed", "error", msg.storeErr.Error()), true)
		}
		if m.details != nil && *m.details >= m.nRows() {
			m.details = nil
		}
		return m.clamp(), nil

	case logsMsg:
		if msg.id != m.logs.loadID {
			return m, nil
		}
		m.logs.loading, m.logs.loaded = false, true
		m.logs.source = msg.source
		if msg.err != nil {
			m.logs.err, m.logs.entries = errText(msg.err), nil
		} else {
			m.logs.err, m.logs.entries = "", msg.entries
		}
		if m.logs.details != nil && *m.logs.details >= len(m.logs.visible()) {
			m.logs.details = nil
		}
		return m.logsClamp(), nil

	case liveTickMsg:
		if msg.id != m.logs.liveID || !m.logs.live {
			return m, nil
		}
		next := liveTick(m.logs.liveID)
		if m.tab != tabLogs || m.logs.loading {
			return m, next
		}
		m, cmd := m.loadLogs()
		return m, tea.Batch(cmd, next)

	case opDoneMsg:
		if msg.id != m.opID {
			return m, nil
		}
		m.busy, m.cancel = "", nil
		if msg.err != nil {
			m = m.setMsg(errText(msg.err), true)
		} else if msg.out != "" {
			m = m.setMsg(i18n.T("rules.ufw_said", "output", msg.out), false)
		}
		return m.reload()

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}
	return m, nil
}

func (m Model) handleKey(k tea.KeyMsg) (Model, tea.Cmd) {
	if k.String() == "ctrl+c" {
		if m.cancel != nil {
			m.cancel()
		}
		return m, tea.Quit
	}
	switch {
	case m.helpOpen:
		switch k.String() {
		case "esc", "enter", "f1", "?", "q":
			m.helpOpen = false
		}
		return m, nil
	case m.confirm != nil:
		return m.confirmKey(k)
	case m.files != nil:
		return m.filesKey(k)
	case m.pick != nil:
		return m.pickKey(k)
	case m.form != nil:
		return m.formKey(k)
	case m.menu != nil:
		return m.menuKey(k)
	case m.details != nil:
		return m.detailsKey(k)
	case m.dockerOpen:
		switch k.String() {
		case "esc", "enter", "q", "p":
			m.dockerOpen = false
		}
		return m, nil
	}

	// keys shared by every tab
	if m.tab != tabLogs || m.logs.details == nil {
		switch k.String() {
		case "q":
			return m, tea.Quit
		case "esc":
			if m.cancel != nil && m.busy != "" {
				m.cancel()
				return m.setMsg(i18n.T("rules.canceling"), false), nil
			}
			m.msg = ""
			return m, nil
		case "tab":
			return m.setTab((m.tab + 1) % numTabs)
		case "shift+tab":
			return m.setTab((m.tab + numTabs - 1) % numTabs)
		case "1":
			return m.setTab(tabRules)
		case "2":
			return m.setTab(tabLogs)
		case "ctrl+e":
			return m.openExport()
		case "ctrl+o":
			return m.openImport()
		case "f10", "alt+m":
			return m.openAppMenu(), nil
		case "f2":
			return m, func() tea.Msg { return OpenSettingsMsg{} }
		case "u":
			return m, func() tea.Msg { return OpenUpdaterMsg{UseCached: m.updateTag != ""} }
		case "f1", "?":
			m.helpOpen = true
			return m, nil
		}
	}
	if m.tab == tabLogs {
		return m.logsKey(k)
	}

	n := m.nRows()
	_, dk, onDisabled := m.disabledAt(m.cursor)
	switch k.String() {
	case "up", "k":
		m.cursor--
	case "down", "j":
		m.cursor++
	case "pgup":
		m.cursor -= m.rowsH()
	case "pgdown":
		m.cursor += m.rowsH()
	case "home", "g":
		m.cursor = 0
	case "end", "G":
		m.cursor = n - 1
	case "enter":
		if n > 0 {
			i := m.cursor
			m.details = &i
		}
	case "delete", "d", "backspace":
		switch {
		case onDisabled:
			return m.askForget(dk)
		case n > 0:
			return m.askDelete(m.cursor)
		}
	case " ", "space", "x":
		if n > 0 {
			return m.toggleRow(m.cursor)
		}
	case "n", "insert", "+":
		return m.openForm(0), nil
	case "i":
		if n > 0 && !onDisabled {
			return m.openInsert(m.cursor)
		}
	case "e":
		return m.askToggle()
	case "r", "f5":
		m.msg = ""
		return m.reload()
	case "p":
		if len(m.docker) > 0 {
			m.dockerOpen = true
		}
	}
	return m.clamp(), nil
}

// ---------- actions ----------

// askDelete confirms removing rule i (and its IPv6 twin, if any).
func (m Model) askDelete(i int) (Model, tea.Cmd) {
	rules := m.rules()
	if i < 0 || i >= len(rules) {
		return m, nil
	}
	targets := []int{i}
	if t := ufw.Twin(rules, i); t >= 0 {
		targets = append(targets, t)
	}
	r := rules[i]
	body := []string{i18n.T("rules.delete_question"), "", "  " + ruleLine(r)}
	if len(targets) > 1 {
		body = append(body, "", i18n.T("rules.delete_twin", "num", rules[targets[1]].Num))
	}
	danger := false
	if m.guardOn() && m.st.Active && ufw.SSHReachable(rules, m.st.Default, m.ssh) &&
		!ufw.SSHReachable(ufw.Without(rules, targets...), m.st.Default, m.ssh) {
		danger = true
		body = append(body, "", i18n.T("rules.ssh_lockout", "ports", m.sshPorts()))
	}
	sel := make([]ufw.Rule, len(targets))
	for k, t := range targets {
		sel[k] = rules[t]
	}
	// delete the highest numbers first: lower numbers stay valid
	sort.Slice(sel, func(a, b int) bool { return sel[a].Num > sel[b].Num })
	m.confirm = &confirmState{
		title:    i18n.T("rules.delete_title"),
		body:     body,
		danger:   danger,
		yesLabel: i18n.T("rules.delete"),
		onYes: func(m Model) (Model, tea.Cmd) {
			b := m.backend
			return m.runOp(i18n.T("rules.deleting"), func(ctx context.Context) (string, error) {
				var last string
				for _, r := range sel {
					out, err := b.Delete(ctx, r)
					if err != nil {
						return "", err
					}
					last = out
				}
				return last, nil
			})
		},
	}
	return m, nil
}

// askToggle confirms enabling or disabling the firewall.
func (m Model) askToggle() (Model, tea.Cmd) {
	if !m.loaded {
		return m, nil
	}
	b := m.backend
	if m.st.Active {
		m.confirm = &confirmState{
			title:    i18n.T("rules.disable_title"),
			body:     []string{i18n.T("rules.disable_body")},
			yesLabel: i18n.T("rules.disable"),
			onYes: func(m Model) (Model, tea.Cmd) {
				return m.runOp(i18n.T("rules.disabling"), b.Disable)
			},
		}
		return m, nil
	}
	body := []string{i18n.T("rules.enable_body")}
	danger := false
	if m.guardOn() && !ufw.SSHReachable(m.rules(), m.st.Default, m.ssh) {
		danger = true
		body = append(body, "", i18n.T("rules.ssh_lockout_enable", "ports", m.sshPorts()))
	}
	m.confirm = &confirmState{
		title:    i18n.T("rules.enable_title"),
		body:     body,
		danger:   danger,
		yesLabel: i18n.T("rules.enable"),
		onYes: func(m Model) (Model, tea.Cmd) {
			return m.runOp(i18n.T("rules.enabling"), b.Enable)
		},
	}
	return m, nil
}

// submitRule adds r, asking first when it would block the SSH session.
func (m Model) submitRule(r ufw.NewRule) (Model, tea.Cmd) {
	b := m.backend
	run := func(m Model) (Model, tea.Cmd) {
		return m.runOp(i18n.T("rules.adding"), func(ctx context.Context) (string, error) {
			return b.Add(ctx, r)
		})
	}
	rules := m.rules()
	if m.guardOn() && m.st.Active && ufw.SSHReachable(rules, m.st.Default, m.ssh) &&
		!ufw.SSHReachable(ufw.With(rules, r.AsRule(), r.Position), m.st.Default, m.ssh) {
		m.confirm = &confirmState{
			title:    i18n.T("rules.add_title"),
			body:     []string{ruleLine(r.AsRule()), "", i18n.T("rules.ssh_lockout_add", "ports", m.sshPorts())},
			danger:   true,
			yesLabel: i18n.T("rules.add"),
			onYes:    run,
		}
		return m, nil
	}
	return run(m)
}

func (m Model) guardOn() bool { return config.Get().SSHGuard }

func (m Model) sshPorts() string {
	s := ""
	for i, p := range m.ssh.Ports {
		if i > 0 {
			s += ", "
		}
		s += strconv.Itoa(p)
	}
	return s
}
