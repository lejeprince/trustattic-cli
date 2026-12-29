package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/trustattic/trustattic-cli/internal/action"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

const (
	// formWidth is the most columns a form takes, so its lines stay readable on a wide terminal.
	formWidth = 100
	// listHeight is the most lines a pick list takes, its title and help included, and shortList that of a page with more than two of them.
	listHeight = 12
	shortList  = 7
)

// Choice is one option of a pick list: what the person reads and what is sent.
type Choice struct{ Label, Value string }

// Field is one question of a form: a pick list when it has choices, else a line of text.
type Field struct {
	Key string
	// Prompt is the title of the question, and Help the line under it.
	Prompt, Help string
	Required     bool
	// Secret answers are typed hidden.
	Secret  bool
	Choices []Choice
	// Many is set when several choices can be picked.
	Many    bool
	Initial []string
	// Refuse is why the answer is not taken; empty when it is.
	Refuse func(answer string) string
}

// Step is one page of a form.
type Step struct {
	Title  string
	Fields []Field
	// Skip is set when the page does not apply to the answers so far; the fields of a skipped page have no answer.
	Skip func(a Answers) bool
	// Refuse is why the page is not complete, for a rule over several fields; empty when it is.
	Refuse func(a Answers) string
}

// Answers are the answers of a form by the key of the field.
type Answers map[string][]string

// one is the answer of a field that takes one value.
func (a Answers) one(key string) string {
	if len(a[key]) == 0 {
		return ""
	}
	return a[key][0]
}

// Form is the form of a screen: n opens it empty, e opens it on the row under the cursor.
type Form struct {
	// Noun is what the form makes, as the title says it.
	Noun string
	// View is the screen the saved item is on.
	View string
	// Update is empty when the form only makes new items.
	Create, Update action.Action
	// Seeded is set when a new item starts from the selected rows, or from the row under the cursor.
	Seeded bool
	// Load reads what the form offers and returns its pages, filled in from the row when there is one.
	Load func(ctx context.Context, project string, r Row, seeds []Row) ([]Step, error)
	// About is what is shown above the questions of the page: read runs again when key changes.
	About func(a Answers, title string) (key string, read func(ctx context.Context, project string) About)
	// Submit sends the answers: a new item when r is nil, else the change of r.
	Submit func(ctx context.Context, project string, r Row, a Answers) (Result, error)
}

// About is the text above the questions, and a link the person can open or copy.
type About struct{ Text, Link string }

// Result is what a submit tells the app besides that it worked.
type Result struct {
	// ID is the item that was saved.
	ID string
	// Note is added to the message.
	Note string
	// Open is set when the page of the item opens at once, so the person sees its state.
	Open bool
}

// formState is a form that is open.
type formState struct {
	// title says what the form does; about, submit and act are what it was opened for.
	title  string
	form   *Form
	act    *RowAction
	filter bool
	row    Row

	steps []Step
	at    int
	texts map[string]*string
	lists map[string]*[]string
	page  *huh.Form

	about    About
	aboutKey string
	// gen tells the answers of a form that is closed from those of the open one.
	gen     int
	err     string
	loading bool
	sending bool
}

type formLoadedMsg struct {
	gen   int
	steps []Step
	err   error
}

type aboutMsg struct {
	gen   int
	key   string
	about About
}

// submitMsg is the end of a submit.
type submitMsg struct {
	result Result
	err    error
}

// openURL opens a link in the browser of the person; a test replaces it.
var openURL = openInBrowser

// onOpenKey handles n and e on a screen that has a form; ok is false when the key is neither.
func (m *Model) onOpenKey(key string) (cmd tea.Cmd, ok bool) {
	form, s := m.screen.view.Form, &m.screen
	if form == nil || (key != "n" && key != "e") || (key == "e" && form.Update.ID == "") {
		return nil, false
	}
	rows := m.visible()
	act, row := form.Create, Row(nil)
	if key == "e" {
		if s.cursor >= len(rows) {
			return nil, true
		}
		act, row = form.Update, rows[s.cursor]
	}

	switch {
	case cli.ReadOnly():
		m.message = "read-only mode: nothing can be changed"
	case !m.permitted(act):
		m.message = "needs permission " + act.Permission
	default:
		return m.openForm(form, row), true
	}
	return nil, true
}

// openForm opens the form on the row, or empty when the row is nil.
func (m *Model) openForm(form *Form, r Row) tea.Cmd {
	title := "New " + form.Noun
	var seeds []Row
	if r != nil {
		title = "Edit " + form.Noun + " " + rowName(r)
	} else if form.Seeded {
		seeds = m.selectedRows()
		if rows := m.visible(); len(seeds) == 0 && m.screen.cursor < len(rows) {
			seeds = rows[m.screen.cursor : m.screen.cursor+1]
		}
	}
	project := m.project
	return m.startForm(&formState{title: title, form: form, row: r}, func(ctx context.Context) ([]Step, error) {
		return form.Load(ctx, project, r, seeds)
	})
}

// startForm shows the form as soon as its pages are loaded.
func (m *Model) startForm(f *formState, load func(ctx context.Context) ([]Step, error)) tea.Cmd {
	m.formGen++
	f.gen, f.loading = m.formGen, true
	m.form = f
	gen := f.gen
	return func() tea.Msg {
		steps, err := load(context.Background())
		return formLoadedMsg{gen, steps, err}
	}
}

func (m *Model) onFormLoaded(msg formLoadedMsg) tea.Cmd {
	f := m.form
	if f == nil || f.gen != msg.gen {
		return nil
	}
	if msg.err != nil {
		m.form = nil
		m.message = msg.err.Error()
		return nil
	}
	f.loading, f.steps = false, msg.steps
	f.texts, f.lists = map[string]*string{}, map[string]*[]string{}
	for _, step := range f.steps {
		for _, field := range step.Fields {
			if field.Many {
				if len(field.Choices) > shortList {
					// What is picked already comes first, so a long list does not hide it.
					slices.SortStableFunc(field.Choices, func(a, b Choice) int {
						return cmp.Compare(btoi(!slices.Contains(field.Initial, a.Value)), btoi(!slices.Contains(field.Initial, b.Value)))
					})
				}
				picked := slices.Clone(field.Initial)
				f.lists[field.Key] = &picked
				continue
			}
			value := strings.Join(field.Initial, ",")
			f.texts[field.Key] = &value
		}
	}
	return m.showPage()
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// answers are the answers so far; a skipped page has none.
func (f *formState) answers() Answers {
	a := Answers{}
	for _, step := range f.steps {
		if step.Skip != nil && step.Skip(a) {
			continue
		}
		for _, field := range step.Fields {
			if field.Many {
				a[field.Key] = slices.Clone(*f.lists[field.Key])
			} else if value := strings.TrimSpace(*f.texts[field.Key]); value != "" {
				a[field.Key] = []string{value}
			}
		}
	}
	return a
}

// neighbour is the next page that applies in the direction of by; -1 when there is none.
func (f *formState) neighbour(by int) int {
	a := f.answers()
	for i := f.at + by; i >= 0 && i < len(f.steps); i += by {
		if f.steps[i].Skip == nil || !f.steps[i].Skip(a) {
			return i
		}
	}
	return -1
}

// formKeys are the keys inside a form, next to those a line of text needs.
func formKeys() *huh.KeyMap {
	keys := huh.NewDefaultKeyMap()
	keys.Quit = key.NewBinding(key.WithDisabled())
	keys.Input.Next = key.NewBinding(key.WithKeys("enter", "tab", "down"), key.WithHelp("enter", "next"))
	keys.Input.Prev = key.NewBinding(key.WithKeys("shift+tab", "up"), key.WithHelp("shift+tab", "previous"))
	keys.Input.Submit = key.NewBinding(key.WithKeys("enter", "tab"), key.WithHelp("enter", "continue"))
	keys.Select.Prev.SetHelp("shift+tab", "previous")
	keys.Select.Submit = key.NewBinding(key.WithKeys("enter", "tab"), key.WithHelp("enter", "continue"))
	keys.MultiSelect.Prev.SetHelp("shift+tab", "previous")
	keys.MultiSelect.Toggle.SetHelp("space", "pick")
	keys.MultiSelect.Filter.SetHelp("/", "find")
	keys.MultiSelect.Next.SetHelp("enter", "next")
	keys.MultiSelect.Submit = key.NewBinding(key.WithKeys("enter", "tab"), key.WithHelp("enter", "continue"))
	return keys
}

// showPage builds the questions of the current page, with the answers given before.
func (m *Model) showPage() tea.Cmd {
	f := m.form
	var fields []huh.Field
	most := listHeight
	if len(f.steps[f.at].Fields) > 2 {
		most = shortList
	}
	for _, field := range f.steps[f.at].Fields {
		options := make([]huh.Option[string], len(field.Choices))
		for i, c := range field.Choices {
			options[i] = huh.NewOption(clean(c.Label), c.Value)
		}
		lines := 1
		if field.Help != "" {
			lines++
		}
		switch {
		case field.Many:
			fields = append(fields, huh.NewMultiSelect[string]().Title(field.Prompt).Description(field.Help).
				Value(f.lists[field.Key]).Options(options...).Height(min(len(options)+lines, most)))
		case field.Choices != nil:
			fields = append(fields, huh.NewSelect[string]().Title(field.Prompt).Description(field.Help).
				Value(f.texts[field.Key]).Options(options...).Height(min(len(options)+lines, most)))
		default:
			mode := huh.EchoModeNormal
			if field.Secret {
				mode = huh.EchoModePassword
			}
			fields = append(fields, huh.NewInput().Title(field.Prompt).Description(field.Help).EchoMode(mode).
				Value(f.texts[field.Key]).Validate(func(answer string) error {
				answer = strings.TrimSpace(answer)
				if answer == "" && field.Required {
					return errors.New(field.Prompt + " is needed")
				}
				if answer != "" && field.Refuse != nil {
					if why := field.Refuse(answer); why != "" {
						return errors.New(why)
					}
				}
				return nil
			}))
		}
	}
	f.page = huh.NewForm(huh.NewGroup(fields...)).WithTheme(huh.ThemeFunc(huh.ThemeBase16)).WithKeyMap(formKeys()).WithShowErrors(false).WithShowHelp(false)
	m.sizeForm()
	return tea.Batch(f.page.Init(), m.readAbout())
}

// aboveMost is how many lines the text over the questions may take, so the question itself is always in sight.
func (m *Model) aboveMost() int { return max(1, m.layout().body-7) }

// sizeForm gives the page the lines that the text around it leaves.
func (m *Model) sizeForm() {
	if f := m.form; f != nil && f.page != nil {
		height := m.layout().body - len(f.above(m.width, m.aboveMost()))
		if f.problem() != "" {
			height -= 2
		}
		f.page.WithWidth(max(10, min(m.width-4, formWidth))).WithHeight(max(3, height))
	}
}

// readAbout reads the text above the questions again when the answers it depends on changed.
func (m *Model) readAbout() tea.Cmd {
	f := m.form
	if f.form == nil || f.form.About == nil {
		return nil
	}
	key, read := f.form.About(f.answers(), f.steps[f.at].Title)
	if key == f.aboutKey {
		return nil
	}
	f.aboutKey = key
	if read == nil {
		f.about = About{}
		return nil
	}
	gen, project := f.gen, m.project
	return func() tea.Msg { return aboutMsg{gen, key, read(context.Background(), project)} }
}

func (m *Model) onAbout(msg aboutMsg) {
	if f := m.form; f != nil && f.gen == msg.gen && f.aboutKey == msg.key {
		f.about = msg.about
	}
}

func (m *Model) onFormKey(msg tea.KeyPressMsg) tea.Cmd {
	f := m.form
	switch {
	case f.sending:
		return nil
	case f.loading:
		if msg.String() == "esc" {
			m.form = nil
		}
		return nil
	}
	switch msg.String() {
	case "esc":
		// In a list that is being searched, Esc ends the search.
		if list, ok := f.page.GetFocusedField().(interface{ GetFiltering() bool }); ok && list.GetFiltering() {
			break
		}
		f.err = ""
		if back := f.neighbour(-1); back >= 0 {
			f.at = back
			return m.showPage()
		}
		m.form = nil
		return nil
	case "ctrl+s":
		if f.filter {
			return m.sendForm(f.answers())
		}
	case "ctrl+o":
		if f.about.Link != "" {
			return m.openLink(f.about.Link)
		}
	case "ctrl+y":
		if f.about.Link != "" {
			return m.copyLink(f.about.Link)
		}
	}
	f.err = ""
	return m.toPage(msg)
}

// toPage hands a message to the questions, and goes on when the page is complete.
func (m *Model) toPage(msg tea.Msg) tea.Cmd {
	f := m.form
	if f == nil || f.page == nil || f.loading || f.sending {
		return nil
	}
	_, cmd := f.page.Update(msg)
	if f.page.State != huh.StateCompleted {
		return tea.Batch(cmd, m.readAbout())
	}

	step, a := f.steps[f.at], f.answers()
	for _, field := range step.Fields {
		if field.Many && field.Required && len(a[field.Key]) == 0 {
			f.err = "pick at least one: space picks, enter goes on"
		}
	}
	if step.Refuse != nil && f.err == "" {
		f.err = step.Refuse(a)
	}
	if f.err != "" {
		return m.showPage()
	}
	if next := f.neighbour(1); next >= 0 {
		f.at = next
		return m.showPage()
	}
	return m.sendForm(a)
}

// sendForm does what the form was opened for.
func (m *Model) sendForm(a Answers) tea.Cmd {
	f, project := m.form, m.project
	if f.filter {
		m.form = nil
		return m.applyFilters(f.steps, a)
	}
	f.sending = true
	if f.act == nil {
		return func() tea.Msg {
			result, err := f.form.Submit(context.Background(), project, f.row, a)
			return submitMsg{result, err}
		}
	}

	var fields []string
	for _, step := range f.steps {
		for _, field := range step.Fields {
			fields = append(fields, strings.Join(a[field.Key], ","))
		}
	}
	p := &pending{act: *f.act, row: f.row, answers: fields}
	if f.act.Action.Confirm == action.ConfirmYes {
		m.form = nil
		m.pending = p
		return nil
	}
	return m.run(p, fields...)
}

// formFailed shows the error of what was sent, with the answers still there.
func (m *Model) formFailed(err error) tea.Cmd {
	m.form.sending, m.form.err = false, err.Error()
	return m.showPage()
}

func (m *Model) onSubmit(msg submitMsg) tea.Cmd {
	f := m.form
	if msg.err != nil {
		return m.formFailed(msg.err)
	}
	done := "created"
	if f.row != nil {
		done = "updated"
	}
	m.message = fmt.Sprintf("Done: %s %s", done, f.form.Noun)
	if msg.result.Note != "" {
		m.message += ". " + msg.result.Note
	}
	m.screen.lastAttempt = time.Time{}
	m.screen.selected = nil
	m.staleLists()
	m.form = nil
	if msg.result.ID == "" {
		return nil
	}
	ref := itemRef{view: f.form.View, id: msg.result.ID}
	if msg.result.Open && !(m.screen.panel && m.pageShows(Row{"id": ref.id})) {
		return m.openItem(ref)
	}
	if m.screen.panel {
		return m.fetch(false)
	}
	m.offer(m.message, "View "+f.form.Noun, func(m *Model) tea.Cmd { return m.openItem(ref) })
	return nil
}

// problem is why the form does not go on: the refusal of the page, or of the answer; empty when nothing is wrong.
func (f *formState) problem() string {
	if f.err != "" || f.page == nil {
		return f.err
	}
	if errs := f.page.Errors(); len(errs) > 0 {
		return errs[0].Error()
	}
	return ""
}

// keys are the keys of the question on show, for the menu.
func (f *formState) keys() []menuKey {
	var keys []menuKey
	if f.page != nil && !f.sending {
		switch f.page.GetFocusedField().(type) {
		case *huh.MultiSelect[string]:
			keys = append(keys, menuKey{"enter", "Next"}, menuKey{"space", "Pick"}, menuKey{"/", "Find"})
		case *huh.Select[string]:
			keys = append(keys, menuKey{"enter", "Choose"}, menuKey{"up/down", "Move"})
		default:
			keys = append(keys, menuKey{"enter", "Next"})
		}
	}
	if f.filter {
		keys = append(keys, menuKey{"ctrl+s", "Apply"})
	}
	back := "Back"
	if f.page == nil || f.neighbour(-1) < 0 {
		back = "Cancel"
	}
	keys = append(keys, menuKey{"esc", back})
	if f.about.Link != "" {
		keys = append(keys, menuKey{"ctrl+o", "Open the link"}, menuKey{"ctrl+y", "Copy the link"})
	}
	return keys
}

// above are the lines over the questions, at most as many as given: what the page is about, and the link with its keys.
func (f *formState) above(width, most int) []string {
	if f.about.Text == "" {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(f.about.Text, "\n") {
		if link, ok := strings.CutPrefix(line, bare); ok {
			lines = append(lines, linkLines(link, width)...)
			continue
		}
		// A line that wraps keeps its indent.
		rest := strings.TrimLeft(line, " ")
		indent := " " + line[:len(line)-len(rest)]
		for _, part := range strings.Split(ansi.Wrap(rest, max(1, min(width-4, formWidth)-len(indent)), ""), "\n") {
			lines = append(lines, indent+part)
		}
	}
	if len(lines) > most {
		lines = lines[:max(0, most-1)]
		// A part of a link is worse than none.
		for len(lines) > 0 && strings.HasPrefix(lines[len(lines)-1], bare) {
			lines = lines[:len(lines)-1]
		}
		lines = append(lines, faint.Render(" … make the window taller to read the rest"))
	}
	return append(lines, "")
}

// formTitle is what the form does, and which of its pages is on show.
func (m *Model) formTitle() string {
	f := m.form
	title := clean(f.title)
	if !f.loading && len(f.steps) > 1 {
		a, count, at := f.answers(), 0, 0
		for i, step := range f.steps {
			if step.Skip == nil || !step.Skip(a) {
				count++
			}
			if i == f.at {
				at = count
			}
		}
		title += fmt.Sprintf(": %s (%d of %d)", f.steps[f.at].Title, at, count)
	}
	return " " + bold.Render(title) + " "
}

// formLines are the form inside the frame.
func (m *Model) formLines() []string {
	f := m.form
	switch {
	case f.loading:
		return []string{" Loading…"}
	case f.sending:
		return []string{" Saving…"}
	}
	lines := f.above(m.width, m.aboveMost())
	if problem := f.problem(); problem != "" {
		lines = append(lines, " "+lipgloss.NewStyle().Foreground(statusRed).Render("Error: "+clean(problem)), "")
	}
	for _, line := range strings.Split(f.page.View(), "\n") {
		lines = append(lines, " "+line)
	}
	return lines
}

// unique makes labels that are the same tell their values apart: a list picks by its label.
func unique(choices []Choice) []Choice {
	count := map[string]int{}
	for _, c := range choices {
		count[c.Label]++
	}
	for i, c := range choices {
		if count[c.Label] > 1 {
			choices[i].Label = c.Label + " (" + cmp.Or(shortID(c.Value), "-") + ")"
		}
	}
	return choices
}
