package updater

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"
)

type uiState int

const (
	stateChecking uiState = iota
	stateUpToDate
	stateDev // development build: updates are disabled
	stateAvailable
	stateInstalling
	stateDone
	stateError
)

type spinTickMsg struct{}
type checkDoneMsg struct {
	seq int
	rel Release
	err error
}
type stageMsg Stage
type installDoneMsg struct {
	path string
	err  error
}

// Handles reports whether msg is an internal message owned by the updater model.
func Handles(msg tea.Msg) bool {
	switch msg.(type) {
	case spinTickMsg, checkDoneMsg, stageMsg, installDoneMsg:
		return true
	}
	return false
}

// Model is the Bubble Tea model for the interactive updater popup.
type Model struct {
	currentVer  string
	currentCode string
	svc         Service
	prefix      string

	width  int
	height int

	state          uiState
	release        Release
	stage          Stage
	installedPath  string
	err            error
	errDuringCheck bool

	focusYes   bool
	focusRetry bool
	spinIdx    int
	checkSeq   int
	done       bool

	ctx     context.Context
	cancel  context.CancelFunc
	stageCh chan Stage
	doneCh  chan installDoneMsg
}

// New creates an updater Model that checks for updates on Init.
func New(currentVer, currentCode string, svc Service) Model {
	ctx, cancel := context.WithCancel(context.Background())
	state := stateChecking
	if IsDevBuild(currentVer) {
		state = stateDev // never check for, or offer, an update over a development build
	}
	return Model{
		currentVer:  currentVer,
		currentCode: currentCode,
		svc:         svc,
		prefix:      zone.NewPrefix(),
		state:       state,
		focusYes:    true,
		focusRetry:  true,
		checkSeq:    1,
		ctx:         ctx,
		cancel:      cancel,
	}
}

// NewWithRelease creates an updater Model pre-populated with a known release,
// skipping the network check when rel is newer than currentVer.
func NewWithRelease(currentVer, currentCode string, svc Service, rel Release) Model {
	m := New(currentVer, currentCode, svc)
	if m.state == stateDev {
		return m
	}
	m.release = rel
	if IsNewer(currentVer, rel.TagName) {
		m.state = stateAvailable
	} else {
		m.state = stateUpToDate
	}
	return m
}

// Done reports whether the updater requested to close.
func (m Model) Done() bool { return m.done }

// Installed reports whether an update finished installing.
func (m Model) Installed() bool { return m.state == stateDone }

func (m Model) yesID() string    { return m.prefix + "yes" }
func (m Model) noID() string     { return m.prefix + "no" }
func (m Model) closeID() string  { return m.prefix + "close" }
func (m Model) cancelID() string { return m.prefix + "cancel" }
func (m Model) retryID() string  { return m.prefix + "retry" }

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	if m.state == stateChecking {
		return tea.Batch(m.checkCmd(), spinTickCmd())
	}
	return nil
}

func spinTickCmd() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return spinTickMsg{} })
}

func (m Model) checkCmd() tea.Cmd {
	ctx, svc, seq := m.ctx, m.svc, m.checkSeq
	return func() tea.Msg {
		rel, err := svc.CheckLatest(ctx)
		return checkDoneMsg{seq: seq, rel: rel, err: err}
	}
}

func waitInstallCmd(stageCh <-chan Stage, doneCh <-chan installDoneMsg) tea.Cmd {
	return func() tea.Msg {
		select {
		case st := <-stageCh:
			return stageMsg(st)
		case res := <-doneCh:
			return res
		}
	}
}

func (m Model) startInstall() (Model, tea.Cmd) {
	m.state = stateInstalling
	m.stage = StageDownloading
	m.stageCh = make(chan Stage, 8)
	m.doneCh = make(chan installDoneMsg, 1)

	ctx, svc, rel := m.ctx, m.svc, m.release
	stageCh, doneCh := m.stageCh, m.doneCh
	go func() {
		path, err := svc.DownloadAndInstall(ctx, rel, func(st Stage) {
			select {
			case stageCh <- st:
			default:
			}
		})
		doneCh <- installDoneMsg{path: path, err: err}
	}()
	return m, tea.Batch(waitInstallCmd(m.stageCh, m.doneCh), spinTickCmd())
}

func (m Model) restartCheck() (Model, tea.Cmd) {
	if m.cancel != nil {
		m.cancel()
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.checkSeq++
	m.state = stateChecking
	m.err = nil
	m.errDuringCheck = false
	m.spinIdx = 0
	return m, tea.Batch(m.checkCmd(), spinTickCmd())
}

func (m Model) quit() (Model, tea.Cmd) {
	if m.cancel != nil {
		m.cancel()
	}
	m.done = true
	return m, tea.Quit
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case spinTickMsg:
		if m.state == stateChecking || m.state == stateInstalling {
			m.spinIdx = (m.spinIdx + 1) % 4
			return m, spinTickCmd()
		}
		return m, nil

	case checkDoneMsg:
		if m.state != stateChecking || msg.seq != m.checkSeq {
			return m, nil
		}
		if msg.err != nil {
			m.state = stateError
			m.err = msg.err
			m.errDuringCheck = true
			m.focusRetry = true
			return m, nil
		}
		m.release = msg.rel
		if IsNewer(m.currentVer, msg.rel.TagName) {
			m.state = stateAvailable
			m.focusYes = true
		} else {
			m.state = stateUpToDate
		}
		return m, nil

	case stageMsg:
		if m.state == stateInstalling {
			m.stage = Stage(msg)
			return m, waitInstallCmd(m.stageCh, m.doneCh)
		}
		return m, nil

	case installDoneMsg:
		if m.state != stateInstalling {
			return m, nil
		}
		if msg.err != nil {
			m.state = stateError
			m.err = msg.err
			m.errDuringCheck = false
			return m, nil
		}
		m.state = stateDone
		m.installedPath = msg.path
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)

	case tea.MouseMsg:
		return m.handleMouse(msg)
	}
	return m, nil
}

func (m Model) handleKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c", "ctrl+q", "esc":
		return m.quit()
	}

	switch m.state {
	case stateAvailable:
		switch k.String() {
		case "left", "right", "tab", "shift+tab", "h", "l":
			m.focusYes = !m.focusYes
		case "enter", " ":
			if m.focusYes {
				return m.startInstall()
			}
			return m.quit()
		case "y", "Y", "s", "S":
			return m.startInstall()
		case "n", "N":
			return m.quit()
		}

	case stateUpToDate, stateDone, stateDev:
		switch k.String() {
		case "enter", " ", "q", "Q":
			return m.quit()
		}

	case stateError:
		if m.errDuringCheck {
			switch k.String() {
			case "left", "right", "tab", "shift+tab", "h", "l":
				m.focusRetry = !m.focusRetry
			case "enter", " ":
				if m.focusRetry {
					return m.restartCheck()
				}
				return m.quit()
			case "r", "R":
				return m.restartCheck()
			case "q", "Q":
				return m.quit()
			}
		} else {
			switch k.String() {
			case "enter", " ", "q", "Q":
				return m.quit()
			}
		}
	}
	return m, nil
}

func (m Model) handleMouse(e tea.MouseMsg) (tea.Model, tea.Cmd) {
	if e.Button != tea.MouseButtonLeft || e.Action != tea.MouseActionRelease {
		return m, nil
	}
	switch m.state {
	case stateChecking, stateInstalling:
		if zone.Get(m.cancelID()).InBounds(e) {
			return m.quit()
		}
	case stateAvailable:
		if zone.Get(m.yesID()).InBounds(e) {
			return m.startInstall()
		}
		if zone.Get(m.noID()).InBounds(e) {
			return m.quit()
		}
	case stateUpToDate, stateDone, stateDev:
		if zone.Get(m.closeID()).InBounds(e) {
			return m.quit()
		}
	case stateError:
		if m.errDuringCheck && zone.Get(m.retryID()).InBounds(e) {
			return m.restartCheck()
		}
		if zone.Get(m.closeID()).InBounds(e) {
			return m.quit()
		}
	}
	return m, nil
}
