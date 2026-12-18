package main

import (
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

var (
	stMuted     = lipgloss.NewStyle().Foreground(lipgloss.Color("#8b8fa3"))
	stOK        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34d399"))
	stErr       = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171"))
	stTab       = lipgloss.NewStyle().Padding(0, 1).MarginRight(1).Foreground(lipgloss.Color("#a78bfa"))
	stTabSel    = lipgloss.NewStyle().Padding(0, 1).MarginRight(1).Bold(true).Foreground(lipgloss.Color("#1e1b2e")).Background(lipgloss.Color("#c084fc"))
	stCursor    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f5d0fe"))
	stPaneOn    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).BorderForeground(lipgloss.Color("#c084fc"))
	stPaneOff   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).BorderForeground(lipgloss.Color("#3f3f55"))
	stLabel     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#c084fc"))
	stErrText   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f87171"))
	stWarnText  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#fbbf24"))
	stCheckOn   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#a78bfa"))
	stCheckOff  = lipgloss.NewStyle().Foreground(lipgloss.Color("#52536b"))
	stCtx       = lipgloss.NewStyle().Foreground(lipgloss.Color("#7dd3fc"))
	stGroup     = lipgloss.NewStyle().Bold(true)
	stCheckedID = lipgloss.NewStyle().Bold(true)
	stSpin      = lipgloss.NewStyle().Foreground(lipgloss.Color("#c084fc"))
)

var ownerPalette = []string{
	"#f472b6", "#38bdf8", "#facc15", "#4ade80", "#fb923c",
	"#22d3ee", "#e879f9", "#a3e635", "#f87171", "#818cf8",
	"#2dd4bf", "#fbbf24", "#60a5fa", "#34d399", "#c084fc",
}

var ownerKnown = map[string]string{
	"openai":    "#34d399",
	"anthropic": "#fb923c",
	"google":    "#60a5fa",
	"deepseek":  "#818cf8",
	"x-ai":      "#e879f9",
	"z-ai":      "#f472b6",
	"meta":      "#38bdf8",
	"mistralai": "#facc15",
}

func ownerStyle(owner string) lipgloss.Style {
	key := strings.ToLower(strings.TrimSpace(owner))
	if c, ok := ownerKnown[key]; ok {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(c))
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return lipgloss.NewStyle().Foreground(lipgloss.Color(ownerPalette[int(h.Sum32())%len(ownerPalette)]))
}

func gradientTitle(s string) string {
	stops := []string{"#f472b6", "#c084fc", "#818cf8", "#38bdf8"}
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if len(runes) == 0 {
			break
		}
		t := 0.0
		if len(runes) > 1 {
			t = float64(i) / float64(len(runes)-1)
		}
		pos := t * float64(len(stops)-1)
		lo := int(pos)
		if lo >= len(stops)-1 {
			lo = len(stops) - 2
			pos = float64(len(stops) - 1)
		}
		frac := pos - float64(lo)
		hex := lerpHex(stops[lo], stops[lo+1], frac)
		b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(hex)).Render(string(r)))
	}
	return b.String()
}

func lerpHex(a, b string, t float64) string {
	parse := func(h string) (int, int, int) {
		var r, g, bl int
		if _, err := fmt.Sscanf(h, "#%02x%02x%02x", &r, &g, &bl); err != nil {
			return 0, 0, 0
		}
		return r, g, bl
	}
	r1, g1, b1 := parse(a)
	r2, g2, b2 := parse(b)
	lerp := func(x, y int) int { return int(float64(x) + (float64(y)-float64(x))*t) }
	return fmt.Sprintf("#%02x%02x%02x", lerp(r1, r2), lerp(g1, g2), lerp(b1, b2))
}

const wideThreshold = 110

type regResultMsg struct {
	idx int
	ids []string
	err string
}
type fetchResultMsg struct {
	models []modelInfo
	err    string
}
type applyResultMsg struct {
	gen     int
	results []applyOne
	applied int
}
type applyOne struct {
	idx int
	ids []string
	err string
}
type previewResultMsg struct {
	idx       int
	content   string
	path      string
	formatted bool
	err       string
	gen       int
}
type backupResultMsg struct {
	label string
	path  string
	err   string
}
type saveResultMsg struct {
	err      string
	revision int64
}
type applyTickMsg struct{ gen int }

type datesStampedMsg struct {
	preset string
	count  int
}

type tuiKeys struct {
	Quit       key.Binding
	Help       key.Binding
	PrevInst   key.Binding
	NextInst   key.Binding
	NewInst    key.Binding
	EditInst   key.Binding
	Backup     key.Binding
	Remove     key.Binding
	Provider   key.Binding
	Fetch      key.Binding
	Toggle     key.Binding
	Up         key.Binding
	Down       key.Binding
	PageUp     key.Binding
	PageDown   bindingAlias
	GotoTop    key.Binding
	GotoBot    key.Binding
	Search     key.Binding
	RawFmt     key.Binding
	FocusTab   key.Binding
	SelectAll  key.Binding
	SelectNone key.Binding
	CycleSort  key.Binding
	ApplyAll   key.Binding
}

type bindingAlias = key.Binding

func newTUIKeys() tuiKeys {
	return tuiKeys{
		Quit:       key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Help:       key.NewBinding(key.WithKeys("h", "?"), key.WithHelp("h", "help")),
		PrevInst:   key.NewBinding(key.WithKeys("left"), key.WithHelp("←/→", "switch config")),
		NextInst:   key.NewBinding(key.WithKeys("right"), key.WithHelp("←/→", "switch config")),
		NewInst:    key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new config")),
		EditInst:   key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit config")),
		Backup:     key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "backup file")),
		Remove:     key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "remove config")),
		Provider:   key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "provider")),
		Fetch:      key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "fetch models")),
		Toggle:     key.NewBinding(key.WithKeys("space", "enter"), key.WithHelp("space", "toggle + apply")),
		Up:         key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:       key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		PageUp:     key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup", "page up")),
		PageDown:   key.NewBinding(key.WithKeys("pgdown"), key.WithHelp("pgdown", "page down")),
		GotoTop:    key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "top")),
		GotoBot:    key.NewBinding(key.WithKeys("G"), key.WithHelp("G", "bottom")),
		Search:     key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		RawFmt:     key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "raw/formatted")),
		FocusTab:   key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "switch pane")),
		SelectAll:  key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "select all (filtered)")),
		SelectNone: key.NewBinding(key.WithKeys("A"), key.WithHelp("A", "clear all")),
		CycleSort:  key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "sort: name/newest/oldest")),
		ApplyAll:   key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "apply: active tab/all tabs")),
	}
}

type paneID int

const (
	paneModels paneID = iota
	panePreview
)

type tuiModel struct {
	store *stateStore
	keys  tuiKeys

	w, h    int
	isReady bool

	state     appState
	activeIdx int

	models     []modelInfo
	checked    map[string]bool
	registered []map[string]bool
	regLoaded  []bool

	cursor      int
	scroll      int
	search      textinput.Model
	isSearching bool

	focus              paneID
	preview            viewport.Model
	helpVP             viewport.Model
	previewFor         int
	previewGen         int
	isPreviewFormatted bool

	spin     spinner.Model
	busy     string
	applyGen int

	status      string
	isStatusErr bool

	isConfirmRemove bool
	isShowHelp      bool

	form      *formState
	providerF *providerFormState

	sessionAPIKey string

	isQuitting bool
}

func newTUIModel(store *stateStore) tuiModel {
	st := store.Snapshot()
	search := textinput.New()
	search.Prompt = "/ "
	search.Placeholder = "filter models…"
	search.SetWidth(30)

	vp := viewport.New()

	gutterStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#6d28d9"))
	vp.LeftGutterFunc = func(info viewport.GutterContext) string {
		if info.Soft {
			return gutterStyle.Render("     │ ")
		}
		if info.Index >= info.TotalLines {
			return gutterStyle.Render("   ~ │ ")
		}
		return gutterStyle.Render(fmt.Sprintf("%4d │ ", info.Index+1))
	}

	helpVP := viewport.New(viewport.WithWidth(60), viewport.WithHeight(10))
	spin := spinner.New(spinner.WithSpinner(spinner.MiniDot))
	spin.Style = stSpin

	m := tuiModel{
		store: store, keys: newTUIKeys(), helpVP: helpVP,
		state: st, search: search, preview: vp, spin: spin,
		previewFor: -1, focus: paneModels,
		checked: map[string]bool{},
	}

	m.setActiveByID(st.ActiveSession().ActiveInstanceID)
	if m.activeIdx < 0 && st.ActiveSession().ActiveInstanceID == "" {
		m.activeIdx = indexOfInstance(st.Instances, st.ActiveID)

		if m.activeIdx >= 0 && st.Instances[m.activeIdx].Slug != m.activeSessionSlug() {
			m.activeIdx = -1
		}
	}
	m.restoreChecked()
	m.rebuildRegisteredSkeletons()
	return m
}

func indexOfInstance(insts []configInstance, id string) int {
	for i, inst := range insts {
		if inst.ID == id {
			return i
		}
	}
	if len(insts) > 0 {
		return 0
	}
	return -1
}

func (m *tuiModel) activeSession() *providerSession {
	return m.state.EnsureSession(m.state.ActiveProvider)
}

func (m *tuiModel) restoreChecked() {
	m.checked = map[string]bool{}
	sess := m.activeSession()
	if sess == nil {
		return
	}
	for _, id := range sess.Checked {
		m.checked[id] = true
	}
	if len(sess.Models) > 0 {
		m.models = sess.Models
	}
	if sess.Search != "" {
		m.search.SetValue(sess.Search)
	}
}

func (m *tuiModel) switchProviderSession(presetName string) {
	if presetName == "" || presetName == m.state.ActiveProvider {
		return
	}

	cur := m.activeSession()
	cur.Models = m.models
	cur.Checked = nil
	for _, mod := range m.models {
		if m.checked[mod.ID] {
			cur.Checked = append(cur.Checked, mod.ID)
		}
	}
	cur.Search = m.search.Value()
	if len(m.models) > 0 && cur.FetchedAt == "" {
		cur.FetchedAt = time.Now().Format(time.RFC3339)
	}
	m.state.ActiveProvider = presetName
	sess := m.activeSession()
	m.models = sess.Models
	m.search.SetValue(sess.Search)
	m.checked = map[string]bool{}
	for _, id := range sess.Checked {
		m.checked[id] = true
	}
	m.cursor, m.scroll = 0, 0
	m.applyGen++

	m.setActiveByID(sessionActiveInstance(m.state.Instances, sess))
}

func (m *tuiModel) rebuildRegisteredSkeletons() {
	m.registered = make([]map[string]bool, len(m.state.Instances))
	m.regLoaded = make([]bool, len(m.state.Instances))
	for i := range m.registered {
		m.registered[i] = map[string]bool{}
	}
}

func (m *tuiModel) activeInstance() *configInstance {
	if m.activeIdx < 0 || m.activeIdx >= len(m.state.Instances) {
		return nil
	}
	return &m.state.Instances[m.activeIdx]
}

func (m *tuiModel) activeInstanceID() string {
	if inst := m.activeInstance(); inst != nil {
		return inst.ID
	}
	return ""
}

func (m *tuiModel) visibleInstances() []configInstance {
	return MatchingInstances(m.state.Instances, m.activeSessionSlug())
}

func (m *tuiModel) visibleIndexOf(globalIdx int) int {
	if globalIdx < 0 || globalIdx >= len(m.state.Instances) {
		return -1
	}
	id := m.state.Instances[globalIdx].ID
	for i, inst := range m.visibleInstances() {
		if inst.ID == id {
			return i
		}
	}
	return -1
}

func (m *tuiModel) globalIndexOf(visiblePos int) int {
	vis := m.visibleInstances()
	if visiblePos < 0 || visiblePos >= len(vis) {
		return -1
	}
	for i, inst := range m.state.Instances {
		if inst.ID == vis[visiblePos].ID {
			return i
		}
	}
	return -1
}

func (m *tuiModel) setActiveGlobal(idx int) {
	if idx < 0 || idx >= len(m.state.Instances) {
		m.activeIdx = -1
		return
	}
	m.activeIdx = idx
	id := m.state.Instances[idx].ID
	m.activeSession().ActiveInstanceID = id
	m.state.ActiveID = id
	m.loadPreviewViewPref()
	m.previewFor = -1
}

func (m *tuiModel) visibleModels() []modelInfo {
	q := strings.ToLower(strings.TrimSpace(m.search.Value()))
	groups := map[string][]modelInfo{}
	var owners []string
	for _, mod := range m.models {
		if q != "" && !strings.Contains(strings.ToLower(mod.ID), q) {
			continue
		}
		if _, ok := groups[mod.Owner]; !ok {
			owners = append(owners, mod.Owner)
		}
		groups[mod.Owner] = append(groups[mod.Owner], mod)
	}
	slices.Sort(owners)
	mode := normalizeSortMode(m.activeSession().SortMode)
	out := make([]modelInfo, 0, len(m.models))
	for _, owner := range owners {
		mods := groups[owner]
		sortModelsBy(mods, mode)
		out = append(out, mods...)
	}
	return out
}

type displayRow struct {
	header bool
	owner  string
	model  modelInfo

	shown, checkedInGroup int
}

func (m *tuiModel) displayRows() []displayRow {
	vis := m.visibleModels()
	rows := make([]displayRow, 0, len(vis)+8)
	for i, mod := range vis {
		if i == 0 || vis[i-1].Owner != mod.Owner {
			checked := 0
			for _, x := range vis[i:] {
				if x.Owner != mod.Owner {
					break
				}
				if m.checked[x.ID] {
					checked++
				}
			}
			shown := 0
			for _, x := range vis[i:] {
				if x.Owner != mod.Owner {
					break
				}
				shown++
			}
			rows = append(rows, displayRow{header: true, owner: mod.Owner, shown: shown, checkedInGroup: checked})
		}
		rows = append(rows, displayRow{model: mod})
	}
	return rows
}

func (m *tuiModel) rowOfModel(id string) int {
	for i, r := range m.displayRows() {
		if !r.header && r.model.ID == id {
			return i
		}
	}
	return -1
}

func (m *tuiModel) cursorModel() (modelInfo, bool) {
	vis := m.visibleModels()
	if m.cursor < 0 || m.cursor >= len(vis) {
		return modelInfo{}, false
	}
	return vis[m.cursor], true
}

func (m *tuiModel) cursorModelID() string {
	if mod, ok := m.cursorModel(); ok {
		return mod.ID
	}
	return ""
}

func (m *tuiModel) anyRegistered(id string) bool {
	for _, inst := range ApplyTargets(m.state.Instances, m.activeSession()) {
		gi := -1
		for i, giInst := range m.state.Instances {
			if giInst.ID == inst.ID {
				gi = i
				break
			}
		}
		if gi < 0 || gi >= len(m.registered) {
			continue
		}
		if set := m.registered[gi]; set != nil && set[id] {
			return true
		}
	}
	return false
}

func (m *tuiModel) applyScopeLabel() string {
	sess := m.activeSession()
	if sess.ApplyAllTabs {
		if sess.Slug != "" {
			return fmt.Sprintf("all %s tabs", sess.Slug)
		}
		return "all tabs"
	}
	if inst := m.activeInstance(); inst != nil {
		label := inst.Label
		if label == "" {
			label = inst.Tool
		}
		return label
	}
	return "active tab"
}

func (m *tuiModel) setActiveByID(id string) {
	idx := -1
	if id != "" {
		for i, inst := range m.state.Instances {
			if inst.ID == id {
				idx = i
				break
			}
		}
	}
	m.setActiveGlobal(idx)
}

func (m *tuiModel) renameSessionSlug(oldSlug, newSlug string) {
	newSlug = canonicalSlug(newSlug)
	if oldSlug == "" || slugEq(oldSlug, newSlug) {
		return
	}
	for i := range m.state.Instances {
		if slugEq(m.state.Instances[i].Slug, oldSlug) {
			m.state.Instances[i].Slug = newSlug
		}
	}
}

func (m *tuiModel) activeSessionSlug() string {
	if s := m.state.ActiveSession(); s != nil {
		return s.Slug
	}
	return ""
}

func (m *tuiModel) setStatus(text string, isErr bool) {
	m.status = text
	m.isStatusErr = isErr
}

func (m *tuiModel) layout() {
	if !m.isReady || m.w <= 0 || m.h <= 0 {
		return
	}
	bodyH := m.h - 3 - 1 - 1
	if bodyH < 3 {
		bodyH = 3
	}
	leftW, rightW := m.paneWidths()
	m.preview.SetWidth(rightW - 4)
	m.helpVP.SetWidth(helpContentW)
	m.helpVP.SetHeight(max(m.h-2, 1))
	m.preview.SetHeight(max(bodyH-2, 1))
	m.search.SetWidth(max(leftW-10, 10))
}

func (m *tuiModel) wide() bool { return m.w >= wideThreshold }

func leftWFor(termW int) int {
	if termW < wideThreshold {
		return termW - 4
	}
	lw := termW * 42 / 100
	if lw < 34 {
		lw = 34
	}
	return lw
}

func (m *tuiModel) paneWidths() (int, int) {
	if !m.wide() {
		return m.w - 4, m.w - 4
	}
	leftW := m.w * 42 / 100
	if leftW < 34 {
		leftW = 34
	}
	rightW := m.w - leftW - 5
	if rightW < 30 {
		rightW = 30
	}
	return leftW, rightW
}

func (m *tuiModel) bodyHeight() int {

	h := m.h - 3 - 1 - 1
	if h < 3 {
		h = 3
	}
	return h
}

func (m *tuiModel) modelsPaneHeight() int {
	bodyH := m.bodyHeight()
	if m.wide() {
		return bodyH
	}
	h := bodyH / 2
	if m.focus == panePreview {
		h = bodyH - h
	}
	if h < 3 {
		h = 3
	}
	return h
}

func (m *tuiModel) listVisibleRows() int {
	h := m.modelsPaneHeight() - 4
	if h < 1 {
		h = 1
	}
	return h
}

func (m *tuiModel) persist() tea.Cmd {
	st := m.state

	sess := st.EnsureSession(st.ActiveProvider)
	sess.Models = m.models
	sess.Checked = nil
	for _, mod := range m.models {
		if m.checked[mod.ID] {
			sess.Checked = append(sess.Checked, mod.ID)
		}
	}
	sess.Search = m.search.Value()
	if len(m.models) > 0 && sess.FetchedAt == "" {
		sess.FetchedAt = time.Now().Format(time.RFC3339)
	}

	if inst := m.activeInstance(); inst != nil {
		sess.ActiveInstanceID = inst.ID
		st.ActiveID = inst.ID
	} else {
		sess.ActiveInstanceID = ""
	}
	data, err := cloneStateBytes(st)
	if err != nil {
		return func() tea.Msg { return saveResultMsg{err: err.Error()} }
	}
	return func() tea.Msg {
		saved, err := m.store.Replace(mustState(data))
		if err != nil {
			return saveResultMsg{err: err.Error()}
		}
		return saveResultMsg{revision: saved.Revision}
	}
}

func cloneStateBytes(st appState) ([]byte, error) {
	return marshalState(st)
}

func mustState(data []byte) appState {
	st, err := unmarshalState(data)
	if err != nil {
		return appState{}
	}
	return st
}

func (m *tuiModel) Init() tea.Cmd {
	return tea.Batch(m.loadRegisteredAll(), m.loadPreview(), m.stampDatesCmd())
}

func (m *tuiModel) stampDatesCmd() tea.Cmd {
	preset := m.state.ActiveProvider
	models := m.models
	needs := false
	for _, mod := range models {
		if mod.ReleaseDate == "" {
			needs = true
			break
		}
	}
	if !needs || modelsDevProviderID(preset) == "" {
		return nil
	}

	cp := append([]modelInfo(nil), models...)
	return func() tea.Msg {
		n := stampReleaseDates(context.Background(), preset, cp, defaultModelsDev)
		return datesStampedMsg{preset: preset, count: n}
	}
}

func (m *tuiModel) loadRegisteredAll() tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(m.state.Instances))
	for i, inst := range m.state.Instances {
		idx, instCopy := i, inst
		cmds = append(cmds, func() tea.Msg {
			t, err := findTarget(instCopy.Tool)
			if err != nil {
				return regResultMsg{idx: idx, err: err.Error()}
			}
			ids, err := t.Registered(instCopy.Path, instCopy.Slug)
			if err != nil {
				return regResultMsg{idx: idx, err: err.Error()}
			}
			return regResultMsg{idx: idx, ids: ids}
		})
	}
	return tea.Batch(cmds...)
}

func (m *tuiModel) loadPreview() tea.Cmd {
	inst := m.activeInstance()
	if inst == nil {
		return nil
	}
	m.previewGen++
	gen, idx := m.previewGen, m.activeIdx
	instCopy := *inst
	formatted := m.isPreviewFormatted
	return func() tea.Msg {
		t, err := findTarget(instCopy.Tool)
		if err != nil {
			return previewResultMsg{idx: idx, gen: gen, err: err.Error()}
		}
		data, err := t.ReadFile(instCopy.Path, instCopy.Slug)
		if err != nil {
			return previewResultMsg{idx: idx, gen: gen, err: err.Error(), path: t.FilePath(instCopy.Path, instCopy.Slug)}
		}
		content := highlightConfigText(string(data))
		isFmt := false
		if formatted {
			if f, ferr := formatConfigText(instCopy.Tool, data); ferr == nil {
				content = highlightConfigText(f)
				isFmt = true
			}
		}
		return previewResultMsg{idx: idx, gen: gen, content: content, path: t.FilePath(instCopy.Path, instCopy.Slug), formatted: isFmt}
	}
}

func (m *tuiModel) doFetch() tea.Cmd {
	p := *m.activeSession()
	key := m.sessionAPIKey
	prov, base, path := p.Preset, p.Base, p.Path
	return func() tea.Msg {
		models, _, ferr := fetchModels(context.Background(), prov, base, path, key)
		if ferr != nil {
			return fetchResultMsg{err: ferr.Error()}
		}
		return fetchResultMsg{models: models}
	}
}

func (m *tuiModel) checkedList() []modelInfo {
	out := make([]modelInfo, 0, len(m.models))
	for _, mod := range m.models {
		if m.checked[mod.ID] {
			out = append(out, mod)
		}
	}
	return out
}

func (m *tuiModel) doApply() tea.Cmd {
	m.applyGen++
	gen := m.applyGen
	models := m.checkedList()
	sess := m.activeSession()
	prov, base, env := sess.Preset, sess.Base, sess.EnvVar

	insts := ApplyTargets(m.state.Instances, sess)

	globalIdx := make([]int, len(insts))
	for i, inst := range insts {
		globalIdx[i] = -1
		for gi, giInst := range m.state.Instances {
			if giInst.ID == inst.ID {
				globalIdx[i] = gi
				break
			}
		}
	}
	return func() tea.Msg {
		res := applyResultMsg{gen: gen, applied: len(models)}
		for i, inst := range insts {
			t, err := findTarget(inst.Tool)
			if err != nil {
				res.results = append(res.results, applyOne{idx: globalIdx[i], err: err.Error()})
				continue
			}
			ids, err := t.Apply(applyRequest{Path: inst.Path, Slug: inst.Slug, Prov: prov, Base: base, Models: models, EnvVar: env})
			if err != nil {
				res.results = append(res.results, applyOne{idx: globalIdx[i], err: err.Error()})
				continue
			}
			res.results = append(res.results, applyOne{idx: globalIdx[i], ids: ids})
		}
		return res
	}
}

func (m *tuiModel) doBackup() tea.Cmd {
	inst := m.activeInstance()
	if inst == nil {
		return nil
	}
	instCopy, label := *inst, inst.Label
	return func() tea.Msg {
		t, err := findTarget(instCopy.Tool)
		if err != nil {
			return backupResultMsg{label: label, err: err.Error()}
		}
		path := t.FilePath(instCopy.Path, instCopy.Slug)
		bak, err := manualBackup(path)
		if err != nil {
			return backupResultMsg{label: label, err: err.Error()}
		}
		return backupResultMsg{label: label, path: bak}
	}
}

func (m *tuiModel) scheduleApply() tea.Cmd {
	m.applyGen++
	gen := m.applyGen
	return tea.Tick(350*time.Millisecond, func(t time.Time) tea.Msg {
		return applyTickMsg{gen: gen}
	})
}

func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.isQuitting {
		return m, tea.Quit
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.isReady = true
		m.layout()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case regResultMsg:
		if msg.idx >= 0 && msg.idx < len(m.registered) {
			set := map[string]bool{}
			for _, id := range msg.ids {
				set[id] = true
			}
			m.registered[msg.idx] = set
			m.regLoaded[msg.idx] = true
		}
		return m, nil

	case previewResultMsg:
		if msg.gen == m.previewGen && msg.idx == m.activeIdx {
			m.previewFor = msg.idx
			if msg.err != "" {
				m.preview.SetContent("Could not read this config file.\n" + msg.err)
			} else {
				m.preview.SetContent(msg.content)
			}
			m.preview.GotoTop()
		}
		return m, nil

	case fetchResultMsg:
		m.busy = ""
		if msg.err != "" {
			m.setStatus("fetch failed: "+msg.err, true)
			return m, nil
		}
		m.models = msg.models
		m.checked = map[string]bool{}
		for _, mod := range m.models {
			if m.anyRegistered(mod.ID) {
				m.checked[mod.ID] = true
			}
		}
		m.activeSession().FetchedAt = time.Now().Format(time.RFC3339)
		m.cursor, m.scroll = 0, 0
		m.setStatus(fmt.Sprintf("%d models found — %d pre-checked (registered)", len(m.models), len(m.checkedList())), false)
		if len(m.checkedList()) == 0 {

			return m, m.persist()
		}
		m.busy = "applying"
		return m, tea.Batch(m.spin.Tick, m.persist(), m.doApply())

	case datesStampedMsg:

		if msg.count > 0 && msg.preset == m.state.ActiveProvider {
			stampReleaseDates(context.Background(), msg.preset, m.models, defaultModelsDev)
			m.activeSession().Models = m.models
			m.clampCursor()
			return m, m.persist()
		}
		return m, nil

	case applyTickMsg:
		if msg.gen != m.applyGen || m.busy == "applying" {
			return m, nil
		}
		if len(m.checkedList()) == 0 {
			return m, nil
		}
		m.busy = "applying"
		return m, tea.Batch(m.spin.Tick, m.doApply())

	case applyResultMsg:
		if msg.gen != m.applyGen {
			return m, nil
		}
		wasBusy := m.busy == "applying"
		if wasBusy {
			m.busy = ""
		}
		failed := 0
		var firstErr string
		for _, r := range msg.results {
			if r.err != "" {
				failed++
				if firstErr == "" {
					firstErr = r.err
				}
				continue
			}
			if r.idx >= 0 && r.idx < len(m.registered) {
				set := map[string]bool{}
				for _, id := range r.ids {
					set[id] = true
				}
				m.registered[r.idx] = set
				m.regLoaded[r.idx] = true
			}
		}
		switch {
		case failed > 0:
			m.setStatus(fmt.Sprintf("applied to %d/%d configs — %s", len(msg.results)-failed, len(msg.results), firstErr), true)
		case len(msg.results) == 0 && wasBusy:

			slug := m.activeSessionSlug()
			if slug == "" {
				slug = "this provider"
			}
			if m.activeSession().ApplyAllTabs {
				m.setStatus(fmt.Sprintf("no %s tabs yet — press n to create one (nothing written)", slug), true)
			} else {
				m.setStatus(fmt.Sprintf("no active %s tab — select or create one with n (nothing written)", slug), true)
			}
		case wasBusy:
			m.setStatus(fmt.Sprintf("applied ✓ %d model(s) to %s", msg.applied, m.applyScopeLabel()), false)
		}
		return m, m.loadPreview()

	case backupResultMsg:
		if msg.err != "" {
			m.setStatus("backup failed ("+msg.label+"): "+msg.err, true)
		} else {
			m.setStatus("backup saved ("+msg.label+"): "+msg.path, false)
		}
		return m, nil

	case saveResultMsg:
		if msg.err != "" {
			m.setStatus("save failed: "+msg.err, true)
		} else if msg.revision > 0 {
			m.state.Revision = msg.revision
		}
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}

	if m.form != nil {
		return m.updateForm(msg)
	}
	if m.providerF != nil {
		return m.updateProviderForm(msg)
	}
	if m.isSearching {
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		m.clampCursor()
		return m, cmd
	}
	return m, nil
}

func (m *tuiModel) clampCursor() {
	vis := m.visibleModels()
	if m.cursor >= len(vis) {
		m.cursor = max(len(vis)-1, 0)
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	rows := m.listVisibleRows()
	if len(vis) == 0 {
		m.scroll = 0
		return
	}

	disp := m.displayRows()
	crow := m.rowOfModel(vis[m.cursor].ID)
	if crow < 0 {
		crow = m.cursor
	}

	anchor := crow
	if crow > 0 && crow-1 < len(disp) && disp[crow-1].header {
		anchor = crow - 1
	}
	if anchor < m.scroll {
		m.scroll = anchor
	}
	if crow >= m.scroll+rows {
		m.scroll = crow - rows + 1
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
	maxScroll := max(len(disp)-rows, 0)
	if m.scroll > maxScroll {
		m.scroll = maxScroll
	}
}

func (m *tuiModel) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.isShowHelp {

		switch {
		case key.Matches(msg, m.keys.Help):
			m.isShowHelp = false
			return m, nil
		case key.Matches(msg, keyEsc):
			m.isShowHelp = false
			return m, nil
		case key.Matches(msg, m.keys.Quit):
			m.isQuitting = true
			return m, tea.Quit
		case key.Matches(msg, m.keys.Up):
			m.helpVP.ScrollUp(1)
		case key.Matches(msg, m.keys.Down):
			m.helpVP.ScrollDown(1)
		case key.Matches(msg, m.keys.PageUp):
			m.helpVP.PageUp()
		case key.Matches(msg, m.keys.PageDown):
			m.helpVP.PageDown()
		case key.Matches(msg, m.keys.GotoTop):
			m.helpVP.GotoTop()
		case key.Matches(msg, m.keys.GotoBot):
			m.helpVP.GotoBottom()
		}
		return m, nil
	}
	if m.form != nil {
		return m.handleFormKey(msg)
	}
	if m.providerF != nil {
		return m.handleProviderKey(msg)
	}

	if m.isSearching {
		if key.Matches(msg, key.NewBinding(key.WithKeys("esc", "enter"))) {
			m.isSearching = false
			m.search.Blur()
			return m, m.persist()
		}
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		m.clampCursor()
		return m, cmd
	}

	switch {
	case key.Matches(msg, m.keys.Quit):
		m.isQuitting = true
		return m, tea.Quit
	case key.Matches(msg, m.keys.Help):
		m.isShowHelp = true
		m.helpVP.SetContent(m.helpContent())
		m.helpVP.GotoTop()
		return m, nil
	case key.Matches(msg, m.keys.FocusTab):
		if m.focus == paneModels {
			m.focus = panePreview
		} else {
			m.focus = paneModels
		}
		return m, nil
	case key.Matches(msg, m.keys.PrevInst):
		return m.switchInstance(-1)
	case key.Matches(msg, m.keys.NextInst):
		return m.switchInstance(1)
	case key.Matches(msg, m.keys.NewInst):
		m.form = newInstanceFormSlug(m.state.Instances, nil, m.activeSessionSlug(), m.w, m.h)
		return m, m.form.focusCmd()
	case key.Matches(msg, m.keys.EditInst):
		if inst := m.activeInstance(); inst != nil {
			m.form = newInstanceForm(m.state.Instances, inst, m.w, m.h)
			return m, m.form.focusCmd()
		}
		return m, nil
	case key.Matches(msg, m.keys.Backup):
		if cmd := m.doBackup(); cmd != nil {
			m.busy = "busy"
			return m, tea.Batch(m.spin.Tick, cmd)
		}
		return m, nil
	case key.Matches(msg, m.keys.Remove):
		if m.activeInstance() != nil {
			if m.isConfirmRemove {
				return m.removeActiveInstance()
			}
			m.isConfirmRemove = true
			m.setStatus("Press d again to remove this config tab (file is not deleted). Any other key cancels.", true)
		}
		return m, nil
	case key.Matches(msg, m.keys.Provider):
		m.providerF = newProviderForm(m.activeSession(), presetList(), m.sessionAPIKey, m.w, m.h)
		m.providerF.sessions = m.state.Sessions
		return m, m.providerF.focusCmd()
	case key.Matches(msg, m.keys.Fetch):
		if m.busy != "" {
			return m, nil
		}
		m.busy = "fetching"
		m.setStatus("fetching models…", false)
		return m, tea.Batch(m.spin.Tick, m.doFetch())
	case key.Matches(msg, m.keys.Search):
		m.isSearching = true
		m.focus = paneModels
		return m, m.search.Focus()
	case key.Matches(msg, m.keys.RawFmt):
		m.isPreviewFormatted = !m.isPreviewFormatted
		inst := m.activeInstance()
		if inst != nil {
			if m.state.PreviewViews == nil {
				m.state.PreviewViews = map[string]string{}
			}
			if m.isPreviewFormatted {
				m.state.PreviewViews[inst.ID] = "formatted"
			} else {
				m.state.PreviewViews[inst.ID] = "raw"
			}
		}
		return m, tea.Batch(m.persist(), m.loadPreview())
	}

	if m.isConfirmRemove {
		m.isConfirmRemove = false
		m.setStatus("", false)
	}

	if m.focus == panePreview {
		var cmd tea.Cmd
		m.preview, cmd = m.preview.Update(msg)
		return m, cmd
	}

	switch {
	case key.Matches(msg, m.keys.Up):
		if m.cursor > 0 {
			m.cursor--
		}
		m.clampCursor()
	case key.Matches(msg, m.keys.Down):
		if m.cursor < len(m.visibleModels())-1 {
			m.cursor++
		}
		m.clampCursor()
	case key.Matches(msg, m.keys.PageUp):
		m.cursor = max(m.cursor-m.listVisibleRows(), 0)
		m.clampCursor()
	case key.Matches(msg, m.keys.PageDown):
		m.cursor = min(m.cursor+m.listVisibleRows(), max(len(m.visibleModels())-1, 0))
		m.clampCursor()
	case key.Matches(msg, m.keys.GotoTop):
		m.cursor = 0
		m.clampCursor()
	case key.Matches(msg, m.keys.GotoBot):
		m.cursor = max(len(m.visibleModels())-1, 0)
		m.clampCursor()
	case key.Matches(msg, m.keys.Toggle):
		if mod, ok := m.cursorModel(); ok {
			if m.checked[mod.ID] {
				delete(m.checked, mod.ID)
			} else {
				m.checked[mod.ID] = true
			}
			m.setStatus("", false)
			return m, tea.Batch(m.persist(), m.scheduleApply())
		}
	case key.Matches(msg, m.keys.SelectAll):
		for _, mod := range m.visibleModels() {
			m.checked[mod.ID] = true
		}
		return m, tea.Batch(m.persist(), m.scheduleApply())
	case key.Matches(msg, m.keys.SelectNone):
		m.checked = map[string]bool{}
		return m, m.persist()
	case key.Matches(msg, m.keys.CycleSort):

		curID := m.cursorModelID()
		sess := m.activeSession()
		sess.SortMode = cycleSortMode(sess.SortMode)
		mode := normalizeSortMode(sess.SortMode)
		if curID != "" {
			for i, mod := range m.visibleModels() {
				if mod.ID == curID {
					m.cursor = i
					break
				}
			}
		}
		m.clampCursor()
		m.setStatus(fmt.Sprintf("sort: %s", sortLabel(mode)), false)
		return m, m.persist()
	case key.Matches(msg, m.keys.ApplyAll):

		sess := m.activeSession()
		sess.ApplyAllTabs = !sess.ApplyAllTabs
		m.setStatus(fmt.Sprintf("apply scope: %s", m.applyScopeLabel()), false)
		if sess.ApplyAllTabs && len(m.checkedList()) > 0 {
			m.busy = "applying"
			return m, tea.Batch(m.spin.Tick, m.persist(), m.doApply())
		}
		return m, m.persist()
	}
	return m, nil
}

func (m *tuiModel) switchInstance(delta int) (tea.Model, tea.Cmd) {

	vis := m.visibleInstances()
	n := len(vis)
	if n == 0 {
		return m, nil
	}
	m.isConfirmRemove = false
	pos := m.visibleIndexOf(m.activeIdx)
	if pos < 0 {
		m.setActiveByID(sessionActiveInstance(m.state.Instances, m.activeSession()))
		return m, tea.Batch(m.persist(), m.loadPreview())
	}
	pos = ((pos+delta)%n + n) % n
	m.setActiveGlobal(m.globalIndexOf(pos))
	m.layout()
	return m, tea.Batch(m.persist(), m.loadPreview())
}

func (m *tuiModel) loadPreviewViewPref() {
	inst := m.activeInstance()
	m.isPreviewFormatted = inst != nil && m.state.PreviewViews[inst.ID] == "formatted"
}

func (m *tuiModel) removeActiveInstance() (tea.Model, tea.Cmd) {
	m.isConfirmRemove = false
	idx := m.activeIdx
	if idx < 0 || idx >= len(m.state.Instances) {
		return m, nil
	}
	label := m.state.Instances[idx].Label
	id := m.state.Instances[idx].ID
	m.state.Instances = append(m.state.Instances[:idx], m.state.Instances[idx+1:]...)
	m.registered = append(m.registered[:idx], m.registered[idx+1:]...)
	m.regLoaded = append(m.regLoaded[:idx], m.regLoaded[idx+1:]...)
	delete(m.state.PreviewViews, id)

	m.activeSession().ActiveInstanceID = sessionActiveInstance(m.state.Instances, m.activeSession())
	m.setActiveByID(m.activeSession().ActiveInstanceID)
	m.setStatus("removed config tab: "+label+" (file untouched)", false)
	return m, tea.Batch(m.persist(), m.loadPreview())
}

func (m *tuiModel) View() tea.View {
	if !m.isReady {
		return tea.NewView("setmodels — loading…")
	}
	var content string
	switch {
	case m.form != nil:
		content = m.renderFormOverlay()
	case m.providerF != nil:
		content = m.renderProviderOverlay()
	case m.isShowHelp:
		content = m.renderHelpOverlay()
	default:
		content = m.renderMain()
	}
	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

func (m *tuiModel) renderMain() string {
	parts := []string{
		m.renderTitle(),
		m.renderTabs(),
		m.renderBody(),
		m.renderStatus(),
		m.renderHelp(),
	}
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m *tuiModel) renderTitle() string {
	right := ""
	title := gradientTitle("setmodels")
	prov := ""
	if m.state.ActiveProvider != "" {
		prov = "  " + lipgloss.NewStyle().Foreground(lipgloss.Color("#7dd3fc")).Render(m.state.ActiveProvider)
	}
	left := title + prov
	gap := max(m.w-lipgloss.Width(left)-lipgloss.Width(right)-2, 1)
	return left + strings.Repeat(" ", gap) + right
}

func (m *tuiModel) renderTabs() string {

	vis := m.visibleInstances()
	slug := m.activeSessionSlug()
	if len(vis) == 0 {
		if slug != "" {
			return stMuted.Render(fmt.Sprintf("no %s tabs — press n to add one", slug))
		}
		return stMuted.Render("no configs — press n to add one")
	}
	var b strings.Builder
	applyAll := m.activeSession().ApplyAllTabs
	for i, inst := range vis {
		label := inst.Label
		if label == "" {
			label = inst.Tool
		}

		if !applyAll && inst.ID == m.activeInstanceID() {
			label += " ●"
		}
		if inst.ID == m.activeInstanceID() {
			b.WriteString(stTabSel.Render(label))
		} else {
			b.WriteString(stTab.Render(label))
		}
		_ = i
	}
	b.WriteString(stMuted.Render("[+]"))
	if slug != "" {
		scope := "active tab only"
		if applyAll {
			scope = "all tabs"
		}
		b.WriteString(stMuted.Render(fmt.Sprintf("  %s session · %s", slug, scope)))
	}
	return b.String()
}

func (m *tuiModel) paneStyle(focused paneID) lipgloss.Style {
	if m.focus == focused {
		return stPaneOn
	}
	return stPaneOff
}

func (m *tuiModel) renderBody() string {
	bodyH := m.bodyHeight()
	leftW, rightW := m.paneWidths()
	if m.wide() {
		left := m.paneStyle(paneModels).Width(leftW).Height(bodyH).Render(m.renderModelList())
		right := m.paneStyle(panePreview).Width(rightW).Height(bodyH).Render(m.renderPreviewPane())
		return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	}

	modelsH := m.modelsPaneHeight()
	previewH := bodyH - modelsH
	if previewH < 3 {
		previewH = 3
	}
	left := m.paneStyle(paneModels).Width(leftW).Height(modelsH).Render(m.renderModelList())
	right := m.paneStyle(panePreview).Width(leftW).Height(previewH).Render(m.renderPreviewPane())
	return lipgloss.JoinVertical(lipgloss.Left, left, right)
}

var (
	hlKey     = lipgloss.NewStyle().Foreground(lipgloss.Color("#f78ec7"))
	hlString  = lipgloss.NewStyle().Foreground(lipgloss.Color("#a5e8a5"))
	hlNumber  = lipgloss.NewStyle().Foreground(lipgloss.Color("#ffcb6b"))
	hlBool    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#ffcb6b"))
	hlNull    = lipgloss.NewStyle().Italic(true).Foreground(lipgloss.Color("#9ca3af"))
	hlComment = lipgloss.NewStyle().Italic(true).Foreground(lipgloss.Color("#6e6888"))
)

func isJSONSpace(c byte) bool { return c == ' ' || c == '\t' }

func highlightConfigLine(line string) string {
	var b strings.Builder
	i := 0
	n := len(line)
	emit := func(s string) { b.WriteString(s) }
	for i < n {
		c := line[i]

		if (strings.HasPrefix(line[i:], "//") || c == '#') && (i == 0 || isJSONSpace(line[i-1])) {
			b.WriteString(hlComment.Render(line[i:]))
			return b.String()
		}
		switch {
		case c == '"':
			j := i + 1
			for j < n {
				if line[j] == '\\' {
					j += 2
					continue
				}
				if line[j] == '"' {
					j++
					break
				}
				j++
			}
			if j > n {
				j = n
			}
			tok := line[i:j]
			k := j
			for k < n && (line[k] == ' ' || line[k] == '\t') {
				k++
			}
			if k < n && line[k] == ':' {
				b.WriteString(hlKey.Render(tok))
			} else {
				b.WriteString(hlString.Render(tok))
			}
			i = j
		case c == '-' || (c >= '0' && c <= '9'):
			j := i
			for j < n && (line[j] == '-' || line[j] == '.' || (line[j] >= '0' && line[j] <= '9') || line[j] == 'e' || line[j] == 'E' || line[j] == '+') {
				j++
			}
			b.WriteString(hlNumber.Render(line[i:j]))
			i = j
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_':
			j := i
			for j < n {
				d := line[j]
				if (d >= 'a' && d <= 'z') || (d >= 'A' && d <= 'Z') || (d >= '0' && d <= '9') || d == '_' || d == '-' || d == '.' {
					j++
				} else {
					break
				}
			}
			word := line[i:j]

			k := j
			for k < n && (line[k] == ' ' || line[k] == '\t') {
				k++
			}
			switch {
			case word == "true" || word == "false":
				b.WriteString(hlBool.Render(word))
			case word == "null" || word == "~":
				b.WriteString(hlNull.Render(word))
			case k < n && line[k] == ':' && (k+1 >= n || line[k+1] != '/'):
				b.WriteString(hlKey.Render(word))
			default:
				emit(word)
			}
			i = j
		default:
			emit(string(c))
			i++
		}
	}
	return b.String()
}

func highlightConfigText(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = highlightConfigLine(l)
	}
	return strings.Join(lines, "\n")
}

func fmtCtx(n int64) string {
	if n <= 0 {
		return ""
	}
	if n >= 1_000_000 {
		return fmt.Sprintf("%dM", n/1_000_000)
	}
	if n >= 1_000 {
		return fmt.Sprintf("%dk", n/1_000)
	}
	return fmt.Sprintf("%d", n)
}

func (m *tuiModel) renderModelList() string {
	vis := m.visibleModels()
	var b strings.Builder

	hdr := fmt.Sprintf("models (%d)", len(m.models))
	if len(m.checkedList()) > 0 {
		hdr += fmt.Sprintf(" · %d selected", len(m.checkedList()))
	}
	hdr += fmt.Sprintf(" · sort %s", sortLabel(m.activeSession().SortMode))
	if m.activeSession().ApplyAllTabs {
		hdr += " · apply all tabs"
	} else {
		hdr += " · apply active tab"
	}
	b.WriteString(stLabel.Render(hdr))
	b.WriteString("\n")
	if m.isSearching || m.search.Value() != "" {
		b.WriteString(stMuted.Render("filter: ") + m.search.View() + "\n")
	} else {
		b.WriteString("\n")
	}
	if len(m.models) == 0 {

		slug := m.activeSessionSlug()
		if slug == "" {
			slug = m.state.ActiveProvider
		}
		b.WriteString(stMuted.Render("no models loaded — press f to fetch"))
		if slug != "" {
			b.WriteString("\n" + stMuted.Render(fmt.Sprintf("clean %s session — its list starts empty", slug)))
		}
		return b.String()
	}
	if len(vis) == 0 {
		b.WriteString(stMuted.Render("no models match the filter"))
		return b.String()
	}
	disp := m.displayRows()
	rows := m.listVisibleRows()
	end := min(m.scroll+rows, len(disp))
	for ri := m.scroll; ri < end; ri++ {
		row := disp[ri]
		if row.header {
			name := row.owner
			if name == "" {
				name = "(unknown)"
			}
			hdr := ownerStyle(row.owner).Render(name)
			cnt := fmt.Sprintf(" (%d)", row.shown)
			if row.checkedInGroup > 0 {
				cnt += fmt.Sprintf(" · %d✓", row.checkedInGroup)
			}
			line := "  " + stGroup.Render(hdr) + stMuted.Render(cnt)
			b.WriteString(line)
			if ri < end-1 {
				b.WriteString("\n")
			}
			continue
		}
		mod := row.model
		isChecked := m.checked[mod.ID]
		var check string
		if isChecked {
			check = stCheckOn.Render("[x]")
		} else {
			check = stCheckOff.Render("[ ]")
		}
		idText := mod.ID
		if isChecked {
			idText = stCheckedID.Render(mod.ID)
		}
		line := check + " " + idText

		if m.anyRegistered(mod.ID) != isChecked {
			line += " " + stWarnText.Render("pending")
		}
		if ctx := fmtCtx(mod.ContextLength); ctx != "" {
			line += "  " + stCtx.Render(ctx+" ctx")
		}

		line = ansi.Truncate(line, max(leftWFor(m.w)-6, 10), "…")
		if mod.ID == m.cursorModelID() && m.focus == paneModels && !m.isSearching {
			line = stCursor.Render("▸ ") + line
		} else {
			line = "  " + line
		}
		b.WriteString(line)
		if ri < end-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (m *tuiModel) renderPreviewPane() string {
	inst := m.activeInstance()
	title := "preview"
	warn := ""
	if inst != nil {
		view := "raw"
		if m.isPreviewFormatted {
			view = "formatted"
		}

		path := inst.Path
		if t, err := findTarget(inst.Tool); err == nil {
			path = t.FilePath(inst.Path, inst.Slug)
		}
		title = fmt.Sprintf("preview: %s (%s) [%s] · r toggle", path, inst.Tool, view)

		if slug := m.activeSessionSlug(); slug != "" && inst.Slug != slug {
			warn = fmt.Sprintf("  ⚠ tab provider %s ≠ session %s", inst.Slug, slug)
		}
	}
	_, rightW := m.paneWidths()
	titleW := max(rightW-4, 10)
	if warn != "" {

		title = ansi.Truncate(title, max(titleW-lipgloss.Width(warn), 10), "…")
	} else {

		title = ansi.Truncate(title, titleW, "…")
	}
	var b strings.Builder
	b.WriteString(stLabel.Render(title))
	if warn != "" {
		b.WriteString(stWarnText.Render(warn))
	}
	b.WriteString("\n")
	if inst == nil {

		slug := m.activeSessionSlug()
		if slug != "" && len(m.state.Instances) > 0 {
			b.WriteString(stMuted.Render(fmt.Sprintf("no %s tabs yet — press n to create one", slug)))
			b.WriteString("\n" + stMuted.Render("other providers' tabs appear in their own sessions"))
		} else {
			b.WriteString(stMuted.Render("no configs yet — press n to add one"))
		}
		return b.String()
	}
	if m.previewFor != m.activeIdx {
		b.WriteString(stMuted.Render("reading " + inst.Label + " config…"))
		return b.String()
	}
	b.WriteString(m.preview.View())
	return b.String()
}

func (m *tuiModel) renderStatus() string {
	left := ""
	switch {
	case m.busy == "fetching":
		left = m.spin.View() + " fetching models…"
	case m.busy == "applying":
		left = m.spin.View() + " applying…"
	case m.status != "":
		if m.isStatusErr {
			left = stErr.Render("✗ " + m.status)
		} else {
			left = stOK.Render("✓ " + m.status)
		}
	}
	if m.busy == "" && m.status == "" {
		left = ""
	}
	return truncVisual(left, m.w)
}

func truncVisual(s string, maxW int) string {
	if maxW <= 0 || lipgloss.Width(s) <= maxW {
		return s
	}

	runes := []rune(s)
	if len(runes) > maxW {
		return string(runes[:maxW])
	}
	return s
}

const helpContentW = 54

type helpSection struct {
	title string
	rows  [][2]string
}

func (m *tuiModel) helpSections() []helpSection {
	return []helpSection{
		{"Navigation", [][2]string{
			{"←/→", "switch config tab"},
			{"tab", "switch pane (models / preview)"},
			{"esc", "back, then quit"},
			{"q", "quit"},
			{"ctrl+c", "quit now"},
			{"h / ?", "this help"},
		}},
		{"Models", [][2]string{
			{"↑/k · ↓/j", "move up / down"},
			{"pgup / pgdown", "page up / down"},
			{"g / G", "top / bottom"},
			{"space / enter", "toggle + apply immediately"},
			{"a / A", "select all (filtered) / clear all"},
			{"/", "filter models"},
			{"s", "sort: name → newest → oldest"},
			{"w", "apply scope: active tab ⇄ all tabs"},
			{"f", "fetch models"},
		}},
		{"Configs", [][2]string{
			{"n", "new config"},
			{"e", "edit config"},
			{"b", "backup file"},
			{"d", "remove config (twice to confirm)"},
			{"p", "provider form"},
			{"r", "raw / formatted preview"},
		}},
	}
}

func (m *tuiModel) helpContent() string {

	bg := lipgloss.Color("#17142a")
	keyStyle := stLabel.Background(bg)
	descStyle := formBlurStyle.Background(bg)
	gapStyle := lipgloss.NewStyle().Background(bg)
	headStyle := ownerStyle("anthropic").Background(bg)
	sections := m.helpSections()
	keyW := 16
	for _, s := range sections {
		for _, r := range s.rows {
			if lipgloss.Width(r[0]) > keyW {
				keyW = lipgloss.Width(r[0])
			}
		}
	}
	var b strings.Builder
	for si, s := range sections {
		if si > 0 {
			b.WriteString(gapStyle.Render(strings.Repeat(" ", helpContentW)) + "\n")
		}
		hdr := headStyle.Render(s.title)
		b.WriteString(hdr + gapStyle.Render(strings.Repeat(" ", max(helpContentW-lipgloss.Width(hdr), 0))) + "\n")
		for _, r := range s.rows {
			line := keyStyle.Render(r[0]) + gapStyle.Render(strings.Repeat(" ", keyW-lipgloss.Width(r[0])+2)) + descStyle.Render(r[1])
			line += gapStyle.Render(strings.Repeat(" ", max(helpContentW-lipgloss.Width(line), 0)))
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

func (m *tuiModel) renderHelpOverlay() string {
	base := m.renderMain()
	view := m.helpVP.View()
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#c084fc")).Background(lipgloss.Color("#17142a")).Padding(0, 1).Render(strings.Join(lines, "\n"))

	bg := lipgloss.NewStyle().Background(lipgloss.Color("#17142a"))
	boxLines := strings.Split(box, "\n")
	boxW := 0
	for _, l := range boxLines {
		if lw := lipgloss.Width(l); lw > boxW {
			boxW = lw
		}
	}
	for i, l := range boxLines {
		if pad := boxW - lipgloss.Width(l); pad > 0 {
			boxLines[i] = bg.Width(boxW).Render(l)
		}
	}
	return compositeOverlay(base, strings.Join(boxLines, "\n"), m.w, m.h)
}

func compositeOverlay(base, box string, w, h int) string {
	baseLines := strings.Split(base, "\n")
	for len(baseLines) < h {
		baseLines = append(baseLines, "")
	}
	boxLines := strings.Split(box, "\n")
	boxW := 0
	for _, l := range boxLines {
		if lw := lipgloss.Width(l); lw > boxW {
			boxW = lw
		}
	}
	left := max((w-boxW)/2, 0)
	top := max((h-len(boxLines))/2, 0)
	out := make([]string, h)
	for y := 0; y < h; y++ {
		line := baseLines[y]
		if y >= top && y-top < len(boxLines) {
			row := boxLines[y-top]
			line = ansi.Cut(line, 0, left) + ansi.Cut(row, 0, boxW) + ansi.Cut(line, left+boxW, w)
		}
		out[y] = ansi.Truncate(line, w, "")
	}
	return strings.Join(out, "\n")
}

func (m *tuiModel) renderHelp() string {
	return stMuted.Render("h help")
}

func runTUI() {

	log.SetOutput(io.Discard)
	if !isTTY(os.Stdin) || !isTTY(os.Stdout) {
		fmt.Fprintln(os.Stderr, "setmodels tui: needs an interactive terminal (stdin and stdout must be TTYs).")
		fmt.Fprintln(os.Stderr, "Use ./setmodels for the web UI instead.")
		os.Exit(2)
	}
	path, err := stateFilePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "setmodels tui: state path:", err)
		os.Exit(1)
	}
	store, err := newStateStore(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err, "(continuing with defaults)")
	}
	model := newTUIModel(store)
	p := tea.NewProgram(&model)
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "setmodels tui:", err)
		os.Exit(1)
	}
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
