package main

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	formInnerW    = 54
	formLabelW    = 13
	formFieldGap  = 1
	formTitleGap  = 1
	formFooterGap = 1
)

var (
	formBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#c084fc")).
			Background(lipgloss.Color("#17142a")).
			Padding(1, 2)
	formTitleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#e9d5ff"))
	formSubStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#8b8fa3"))
	formLabelStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#f472b6"))
	formBlurStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#a5a3bd"))
	formHintStyle   = lipgloss.NewStyle().Italic(true).Foreground(lipgloss.Color("#7dd3fc"))
	formFooterStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#6b7280"))
	formKeyStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#c084fc"))
	formPillStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#1e1b2e")).Background(lipgloss.Color("#c084fc")).Padding(0, 1)
	formPillDim     = lipgloss.NewStyle().Foreground(lipgloss.Color("#a78bfa")).Background(lipgloss.Color("#2a2444")).Padding(0, 1)
)

var (
	keyEsc     = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel"))
	keyEnter   = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save"))
	keyTabNext = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field"))
	keyTabPrev = key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous field"))
	keyCycleL  = key.NewBinding(key.WithKeys("left", "h"))
	keyCycleR  = key.NewBinding(key.WithKeys("right", "l"))
)

func makeFormInput(placeholder string, width int) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = placeholder
	ti.SetWidth(width)

	styles := textinput.DefaultStyles(true)
	darkBG := lipgloss.Color("#17142a")
	styles.Focused.Prompt = lipgloss.NewStyle().Background(darkBG).Foreground(lipgloss.Color("#f472b6"))
	styles.Focused.Text = lipgloss.NewStyle().Background(darkBG).Foreground(lipgloss.Color("#fbcfe8"))
	styles.Focused.Placeholder = lipgloss.NewStyle().Background(darkBG).Faint(true).Foreground(lipgloss.Color("#8b8fa3"))
	styles.Focused.Suggestion = lipgloss.NewStyle().Background(darkBG).Foreground(lipgloss.Color("#8b8fa3"))
	styles.Blurred.Prompt = lipgloss.NewStyle().Background(darkBG).Foreground(lipgloss.Color("#c084fc"))
	styles.Blurred.Text = lipgloss.NewStyle().Background(darkBG).Foreground(lipgloss.Color("#ddd6fe"))
	styles.Blurred.Placeholder = lipgloss.NewStyle().Background(darkBG).Faint(true).Foreground(lipgloss.Color("#6b7280"))
	styles.Blurred.Suggestion = lipgloss.NewStyle().Background(darkBG).Foreground(lipgloss.Color("#6b7280"))
	ti.SetStyles(styles)
	return ti
}

func (m *tuiModel) placeForm(box string) string {
	if m.w <= 0 || m.h <= 0 {
		return box
	}
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
}

func formFieldLabel(label string, focused bool) string {
	text := label
	if focused {
		text = "▸ " + label
		return formLabelStyle.Width(formLabelW).Render(text)
	}
	return formBlurStyle.Width(formLabelW).Render("  " + text)
}

func formField(label, value string, focused bool) string {
	underline := lipgloss.NewStyle().Foreground(lipgloss.Color("#4c1d95"))
	if focused {
		underline = lipgloss.NewStyle().Foreground(lipgloss.Color("#f472b6"))
	}
	valW := formInnerW - formLabelW - 1
	rule := underline.Render(strings.Repeat("─", valW))

	val := ansi.Truncate(value, valW+1, "")
	val = strings.TrimRight(val, " ")
	row := formFieldLabel(label, focused) + " " + val
	return row + "\n" + strings.Repeat(" ", formLabelW+1) + rule
}

func formSelector(value string, focused bool) string {
	if focused {
		return formBlurStyle.Render("‹ ") + formPillStyle.Render(value) + formBlurStyle.Render(" ›")
	}
	return formPillDim.Render(value)
}

func formTitle(icon, title, subtitle string) string {
	return formTitleStyle.Render(icon+"  "+title) + "\n" +
		formSubStyle.Render("  "+subtitle) + "\n"
}

func formFooter(parts ...string) string {
	return formFooterStyle.Render(strings.Join(parts, "  ·  "))
}

func formKeyHint(key, desc string) string {
	return formKeyStyle.Render(key) + " " + formFooterStyle.Render(desc)
}

func formGap(n int) string {
	return strings.Repeat("\n", n)
}

const (
	instFieldTool = iota
	instFieldLabel
	instFieldPath
	instFieldCount
)

type formState struct {
	isEditing bool
	editID    string
	// slug is inherited read-only from the home session (Add) or the tab
	// itself (Edit). The home Provider ID field owns it — this form must
	// not ask again, or a mistyped slug hides the tab from this session.
	slug    string
	tools   []string
	toolIdx int
	inputs  [instFieldCount]textinput.Model
	focus   int
	err     string
	termW   int

	replaceField int
}

func toolNames() []string {
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		out = append(out, t.Tool())
	}
	return out
}

func toolIndex(tools []string, tool string) int {
	for i, t := range tools {
		if t == tool {
			return i
		}
	}
	return 0
}

func newInstanceForm(insts []configInstance, edit *configInstance, termW, termH int) *formState {
	return newInstanceFormSlug(insts, edit, "", termW, termH)
}

func newInstanceFormSlug(_ []configInstance, edit *configInstance, defaultSlug string, termW, termH int) *formState {
	tools := toolNames()
	f := &formState{tools: tools, termW: termW}
	w := formInnerW - formLabelW - 1
	f.inputs[instFieldLabel] = makeFormInput("e.g. dsh web", w)
	f.inputs[instFieldPath] = makeFormInput("~/.dsh/profiles/web/cordis.patch.yml", w)
	if edit != nil {
		f.isEditing = true
		f.editID = edit.ID
		f.toolIdx = toolIndex(tools, edit.Tool)
		f.inputs[instFieldLabel].SetValue(edit.Label)
		f.inputs[instFieldPath].SetValue(edit.Path)
		f.slug = edit.Slug
		f.focus = instFieldLabel
	} else {
		f.toolIdx = toolIndex(tools, "dsh")
		f.inputs[instFieldPath].SetValue(toolDefPath(tools[f.toolIdx]))
		f.slug = defaultSlug
		if f.slug == "" {
			f.slug = "kenari-id"
		}
		f.focus = instFieldTool
	}

	if !f.isEditing {
		f.replaceField = instFieldPath
	} else {
		f.replaceField = -1
	}
	f.applyFocus()
	return f
}

func toolDefPath(tool string) string {
	t, err := findTarget(tool)
	if err != nil {
		return ""
	}
	return t.DefaultPath()
}

func (f *formState) applyFocus() {
	for i := range f.inputs {
		f.inputs[i].Blur()
	}
	if f.focus != instFieldTool {
		f.inputs[f.focus].Focus()
	}
}

func (f *formState) focusCmd() tea.Cmd {
	if f.focus == instFieldTool {
		return nil
	}
	return f.inputs[f.focus].Focus()
}

func (f *formState) cycleTool(delta int, isEditing bool) {
	prev := f.tools[f.toolIdx]
	n := len(f.tools)
	f.toolIdx = ((f.toolIdx+delta)%n + n) % n

	cur := f.inputs[instFieldPath].Value()
	if !isEditing || cur == toolDefPath(prev) {
		f.inputs[instFieldPath].SetValue(toolDefPath(f.tools[f.toolIdx]))
		if !isEditing && f.replaceField == instFieldPath {

			f.setReplaceField(instFieldPath)
		}
	}
}

func (f *formState) setReplaceField(idx int) { f.replaceField = idx }

func (f *formState) view() string {
	var b strings.Builder
	title := "Add config"
	if f.isEditing {
		title = "Edit config"
	}
	b.WriteString(formTitle("◆", title, "Applies to every configured file."))
	b.WriteString(formGap(formTitleGap))

	b.WriteString(formField("Tool", formSelector(f.tools[f.toolIdx], f.focus == instFieldTool), f.focus == instFieldTool))
	b.WriteString(formGap(formFieldGap))

	fields := []struct {
		idx   int
		label string
	}{
		{instFieldLabel, "Label"},
		{instFieldPath, "Config path"},
	}
	for _, fld := range fields {
		b.WriteString(formField(fld.label, f.inputs[fld.idx].View(), f.focus == fld.idx))
		b.WriteString(formGap(formFieldGap))
	}
	// Provider ID is read-only here: it comes from the home session.
	b.WriteString(formField("Provider ID", f.slug, false))
	b.WriteString(formGap(formFieldGap))
	b.WriteString(formHintStyle.Render(strings.Repeat(" ", formLabelW+1) + "Goose: <id> → provider ID (home)."))
	if f.err != "" {
		b.WriteString(formGap(formFieldGap) + stErrText.Render("✗ "+f.err))
	}
	b.WriteString(formGap(formFooterGap) + formFooter(
		formKeyHint("tab", "move"),
		formKeyHint("←/→", "tool"),
		formKeyHint("enter", "save"),
		formKeyHint("esc", "cancel"),
	))
	return formBoxStyle.Width(formInnerW + 4).Render(b.String())
}

func (m *tuiModel) handleFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.form
	switch {
	case key.Matches(msg, keyEsc):
		m.form = nil
		return m, nil
	case key.Matches(msg, keyTabNext):
		f.focus = (f.focus + 1) % instFieldCount
		f.applyFocus()
		return m, f.focusCmd()
	case key.Matches(msg, keyTabPrev):
		f.focus = (f.focus + instFieldCount - 1) % instFieldCount
		f.applyFocus()
		return m, f.focusCmd()
	case key.Matches(msg, keyEnter):
		return m.saveInstanceForm()
	}
	if f.focus == instFieldTool {
		switch {
		case key.Matches(msg, keyCycleL):
			f.cycleTool(-1, f.isEditing)
		case key.Matches(msg, keyCycleR):
			f.cycleTool(1, f.isEditing)
		}
		return m, nil
	}

	if f.replaceField == f.focus && f.replaceField >= 0 {
		ks := msg.Keystroke()
		if len(ks) == 1 && ks != " " {
			f.inputs[f.focus].SetValue("")
		}
		f.replaceField = -1
	}
	var cmd tea.Cmd
	m.form.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return m, cmd
}

func (m *tuiModel) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	f := m.form
	if f == nil || f.focus == instFieldTool {
		return m, nil
	}
	var cmd tea.Cmd
	m.form.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return m, cmd
}

func (m *tuiModel) saveInstanceForm() (tea.Model, tea.Cmd) {
	f := m.form
	tool := f.tools[f.toolIdx]
	label := strings.TrimSpace(f.inputs[instFieldLabel].Value())
	path := strings.TrimSpace(f.inputs[instFieldPath].Value())
	// Inherited from home (Add) or kept from the tab (Edit); never typed here.
	slug := canonicalSlug(f.slug)
	if label == "" || path == "" {
		f.err = "Label and config path are required."
		return m, nil
	}
	var idx int
	if f.isEditing {
		idx = indexOfInstance(m.state.Instances, f.editID)
		if idx < 0 {
			f.err = "This config no longer exists."
			return m, nil
		}
		m.state.Instances[idx].Tool = tool
		m.state.Instances[idx].Label = label
		m.state.Instances[idx].Path = path
		m.state.Instances[idx].Slug = slug
		if idx < len(m.registered) {
			m.registered[idx] = map[string]bool{}
			m.regLoaded[idx] = false
		}
	} else {
		m.state.Instances = append(m.state.Instances, configInstance{
			ID: newInstanceID(), Tool: tool, Label: label, Path: path, Slug: slug,
		})
		idx = len(m.state.Instances) - 1
		m.registered = append(m.registered, map[string]bool{})
		m.regLoaded = append(m.regLoaded, false)
	}

	m.setActiveGlobal(idx)
	m.form = nil
	if slugEq(slug, m.activeSessionSlug()) {
		m.setStatus("config saved: "+label, false)
	} else {
		m.setStatus(fmt.Sprintf("config saved: %s (Provider ID %q \u2014 this session is %q, so the tab shows there)", label, slug, m.activeSessionSlug()), false)
	}
	return m, tea.Batch(m.persist(), m.loadRegisteredOne(idx), m.loadPreview())
}

func (m *tuiModel) loadRegisteredOne(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.state.Instances) {
		return nil
	}
	inst := m.state.Instances[idx]
	return func() tea.Msg {
		t, err := findTarget(inst.Tool)
		if err != nil {
			return regResultMsg{idx: idx, err: err.Error()}
		}
		ids, err := t.Registered(inst.Path, inst.Slug)
		if err != nil {
			return regResultMsg{idx: idx, err: err.Error()}
		}
		return regResultMsg{idx: idx, ids: ids}
	}
}

func (m *tuiModel) renderFormOverlay() string {
	return m.placeForm(m.form.view())
}

const (
	provFieldPreset = iota
	provFieldSlug
	provFieldBase
	provFieldPath
	provFieldEnvVar
	provFieldAPIKey
	provFieldCount
)

type providerFormState struct {
	presets []preset
	idx     int
	inputs  [provFieldCount]textinput.Model
	focus   int
	err     string
	termW   int

	sessions map[string]*providerSession
}

func newProviderForm(cur *providerSession, presets []preset, apiKey string, termW, _ int) *providerFormState {
	f := &providerFormState{presets: presets, termW: termW}
	if cur != nil {
		f.idx = 0
		for i, p := range presets {
			if p.Name == cur.Preset {
				f.idx = i
				break
			}
		}
	}
	w := formInnerW - formLabelW - 1
	f.inputs[provFieldSlug] = makeFormInput("kenari-id", w)
	f.inputs[provFieldBase] = makeFormInput("https://provider.example", w)
	f.inputs[provFieldPath] = makeFormInput("/v1/models", w)
	f.inputs[provFieldEnvVar] = makeFormInput("KENARI_ID_API_KEY", w)
	f.inputs[provFieldAPIKey] = makeFormInput("sk-… (empty for local providers)", w)
	f.inputs[provFieldAPIKey].EchoMode = textinput.EchoPassword
	f.inputs[provFieldAPIKey].EchoCharacter = '•'
	if cur != nil {
		f.inputs[provFieldSlug].SetValue(cur.Slug)
		f.inputs[provFieldBase].SetValue(cur.Base)
		f.inputs[provFieldPath].SetValue(cur.Path)
		f.inputs[provFieldEnvVar].SetValue(cur.EnvVar)
	}
	f.inputs[provFieldAPIKey].SetValue(apiKey)
	f.focus = provFieldPreset
	f.applyFocus()
	return f
}

func (f *providerFormState) applyFocus() {
	for i := range f.inputs {
		f.inputs[i].Blur()
	}
	if f.focus != provFieldPreset {
		f.inputs[f.focus].Focus()
	}
}

func (f *providerFormState) focusCmd() tea.Cmd {
	if f.focus == provFieldPreset {
		return nil
	}
	return f.inputs[f.focus].Focus()
}

func (f *providerFormState) cyclePreset(delta int) {
	n := len(f.presets)
	if n == 0 {
		return
	}
	f.idx = ((f.idx+delta)%n + n) % n
	p := f.presets[f.idx]

	if s := f.sessions[p.Name]; s != nil {
		f.inputs[provFieldSlug].SetValue(s.Slug)
		f.inputs[provFieldBase].SetValue(s.Base)
		f.inputs[provFieldPath].SetValue(s.Path)
		f.inputs[provFieldEnvVar].SetValue(s.EnvVar)
		return
	}
	f.inputs[provFieldSlug].SetValue(presetSlug(p.Name))
	f.inputs[provFieldBase].SetValue(p.Base)
	f.inputs[provFieldPath].SetValue(p.Path)
	f.inputs[provFieldEnvVar].SetValue(p.EnvVar)
}

func (f *providerFormState) view() string {
	var b strings.Builder
	b.WriteString(formTitle("◆", "Provider", "The API key stays in memory only — never saved."))
	b.WriteString(formGap(formTitleGap))

	presetName := ""
	if len(f.presets) > 0 {
		presetName = f.presets[f.idx].Name
	}
	b.WriteString(formField("Preset", formSelector(presetName, f.focus == provFieldPreset), f.focus == provFieldPreset))
	b.WriteString(formGap(formFieldGap))

	fields := []struct {
		idx   int
		label string
		hint  string
	}{
		{provFieldSlug, "Provider ID", "writes go only to tabs with this ID"},
		{provFieldBase, "Base URL", ""},
		{provFieldPath, "Models path", ""},
		{provFieldEnvVar, "API key var", "written into generated config"},
		{provFieldAPIKey, "API key", "optional — empty for local providers"},
	}
	for i, fld := range fields {
		b.WriteString(formField(fld.label, f.inputs[fld.idx].View(), f.focus == fld.idx))
		if fld.hint != "" && f.focus == fld.idx {
			b.WriteString("\n" + formHintStyle.Render(strings.Repeat(" ", formLabelW+1)+fld.hint))
		}
		if i < len(fields)-1 {
			b.WriteString(formGap(formFieldGap))
		}
	}
	if f.err != "" {
		b.WriteString(formGap(formFieldGap) + stErrText.Render("✗ "+f.err))
	}
	b.WriteString(formGap(formFooterGap) + formFooter(
		formKeyHint("tab", "move"),
		formKeyHint("←/→", "preset"),
		formKeyHint("↵", "save"),
		formKeyHint("esc", "cancel"),
	))
	return formBoxStyle.Width(formInnerW + 4).Render(b.String())
}

func (m *tuiModel) handleProviderKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.providerF
	switch {
	case key.Matches(msg, keyEsc):
		m.providerF = nil
		return m, nil
	case key.Matches(msg, keyTabNext):
		f.focus = (f.focus + 1) % provFieldCount
		f.applyFocus()
		return m, f.focusCmd()
	case key.Matches(msg, keyTabPrev):
		f.focus = (f.focus + provFieldCount - 1) % provFieldCount
		f.applyFocus()
		return m, f.focusCmd()
	case key.Matches(msg, keyEnter):
		return m.saveProviderForm()
	}
	if f.focus == provFieldPreset {
		switch {
		case key.Matches(msg, keyCycleL):
			f.cyclePreset(-1)
		case key.Matches(msg, keyCycleR):
			f.cyclePreset(1)
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.providerF.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return m, cmd
}

func (m *tuiModel) updateProviderForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	f := m.providerF
	if f == nil || f.focus == provFieldPreset {
		return m, nil
	}
	var cmd tea.Cmd
	m.providerF.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	return m, cmd
}

func (m *tuiModel) saveProviderForm() (tea.Model, tea.Cmd) {
	f := m.providerF
	base := strings.TrimSpace(f.inputs[provFieldBase].Value())
	if base == "" {
		f.err = "Base URL is required."
		return m, nil
	}
	presetName := ""
	if len(f.presets) > 0 {
		presetName = f.presets[f.idx].Name
	}
	slug := strings.TrimSpace(f.inputs[provFieldSlug].Value())
	if slug == "" {
		f.err = "Provider ID is required — it scopes which config tabs this session writes."
		return m, nil
	}

	if presetName != m.state.ActiveProvider {
		m.switchProviderSession(presetName)
	}
	sess := m.activeSession()

	oldSlug := sess.Slug
	if oldSlug != slug {
		m.renameSessionSlug(oldSlug, slug)
	}
	sess.Slug = slug
	sess.Base = base
	sess.Path = strings.TrimSpace(f.inputs[provFieldPath].Value())
	sess.EnvVar = strings.TrimSpace(f.inputs[provFieldEnvVar].Value())

	m.setActiveByID(sessionActiveInstance(m.state.Instances, sess))
	m.sessionAPIKey = f.inputs[provFieldAPIKey].Value()
	m.providerF = nil
	if len(m.models) == 0 {
		m.setStatus(fmt.Sprintf("provider saved: %s [%s] — press f to fetch", presetName, slug), false)
	} else {
		m.setStatus(fmt.Sprintf("provider saved: %s [%s] — restored %d cached models, press f to refetch", presetName, slug, len(m.models)), false)
	}
	return m, tea.Batch(m.persist(), m.loadPreview(), m.stampDatesCmd())
}

func (m *tuiModel) renderProviderOverlay() string {
	return m.placeForm(m.providerF.view())
}
