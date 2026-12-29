package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
)

var (
	statusGreen  = lipgloss.Color("2")
	statusYellow = lipgloss.Color("3")
	statusRed    = lipgloss.Color("1")
	statusGrey   = lipgloss.Color("8")
	linkColour   = lipgloss.Color("6")
)

var (
	bold    = lipgloss.NewStyle().Bold(true)
	faint   = lipgloss.NewStyle().Faint(true)
	reverse = lipgloss.NewStyle().Reverse(true)

	brandStyle = lipgloss.NewStyle().Foreground(linkColour).Bold(true)
)

const help = ` Moving around
 Enter        the details of the row; on Home, on projects and on accounts it opens the row
 Esc, q       back to the screen before; first it clears the selection and the filter
 :            go to a screen, such as :resources; the names are shown while you type, Tab completes, Enter opens
              :backups shop opens the screen in that project; :q quits
 1-9          switch to the numbered project and stay on the same kind of screen

 What belongs to the row, in a table and on its details
 R            resources of a connection or a schedule
 B            backups of a connection, a resource, a schedule or a run
 T            restores of a resource or a backup
 H            history of a schedule
 P            copies of a backup
 o            the connection of the row

 On a details page
 up, down     move over the links; Enter opens the link or copies the value; Tab works too

 Finding
 f            filter by type, connection, region, tag or status, picked from lists
 /            search the loaded rows; /connection=name and /key=value filter in the API
 s, S         sort by the next column, reverse the order

 Changing
 n            new connection, schedule, member, project, account or token; on resources a schedule of the selected ones
 e            edit the row
 E            edit a schedule as YAML in $EDITOR
 Space        select the row; an action then works on all selected rows
 r, p         run a schedule or restore a backup, pause or resume a schedule
 c            check a connection, copy a backup to a bucket
 ctrl+d       delete, remove or revoke the row
 l            on members: leave the project
 u            on projects: use the project without opening it
 v            open what comes next, when the message offers it

 In a form
 Enter        the next question, and at the end save
 Space        pick in a list of several; / finds in the list
 Esc          the page before, and on the first page cancel
 ctrl+s       apply the filters without going through the other lists
 ctrl+o       open the link in the browser; ctrl+y copies it

 y            the row as YAML
 ctrl+r       refresh now
 ctrl+e       show or hide the header
 ?            this help
 :q, ctrl+c   quit`

// clean drops control characters: text from a customer's cloud must not move
// the cursor or send commands to the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// rowName is what a person types to confirm an action on the row: its name, or its account's name, or its account's email.
func rowName(r Row) string {
	return cmp.Or(text(r["name"]), text(lookup(r, "account.name")), text(lookup(r, "account.email")))
}

// text is a field of a row as one line of cleaned text.
func text(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return clean(v)
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case []any:
		names := make([]string, len(v))
		for i, item := range v {
			name, ok := item.(string)
			if !ok {
				names = nil
				break
			}
			names[i] = name
		}
		if len(names) > 0 {
			return clean(strings.Join(names, ", "))
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return clean(fmt.Sprint(v))
	}
	return clean(string(b))
}

// cell is the field of a row as its column prints it; details and YAML keep the value of the API.
func (m *Model) cell(r Row, c Column) string {
	if c.Cell != nil {
		return clean(c.Cell(m, r))
	}
	if c.Status {
		return statusWord(m.screen.view.Name, text(lookup(r, c.Key)))
	}
	return fieldCell(r, c)
}

// fieldCell is the field of the row at the key of the column, made readable: the last part of a cloud id, a time in local time.
func fieldCell(r Row, c Column) string {
	full := text(lookup(r, c.Key))
	switch {
	case c.ProviderID:
		return cmp.Or(full[strings.LastIndexAny(full, ":/")+1:], "unknown")
	}
	if at, err := time.Parse(time.RFC3339, full); err == nil {
		return at.Local().Format("2006-01-02 15:04")
	}
	return full
}

// words is a field name as a label: created_at is Created at.
func words(key string) string {
	key = strings.TrimSpace(strings.ReplaceAll(clean(key), "_", " "))
	if key == "" {
		return ""
	}
	key = strings.ToUpper(key[:1]) + key[1:]
	if rest, ok := strings.CutSuffix(key, " id"); ok {
		return rest + " ID"
	}
	if key == "Id" {
		return "ID"
	}
	return key
}

// details is a row as aligned labels and values: plain fields first, then each object and list under its name.
func details(r Row) string {
	var b strings.Builder
	writeDetails(&b, r, " ")
	return b.String()
}

func writeDetails(b *strings.Builder, fields map[string]any, indent string) {
	nested := func(v any) bool {
		switch v := v.(type) {
		case map[string]any:
			return len(v) > 0
		case []any:
			return slices.ContainsFunc(v, func(item any) bool { _, plain := item.(string); return !plain })
		}
		return false
	}
	width := 0
	for k, v := range fields {
		if !nested(v) {
			width = max(width, lipgloss.Width(words(k)))
		}
	}
	keys := slices.Sorted(maps.Keys(fields))
	for _, k := range keys {
		if nested(fields[k]) {
			continue
		}
		value := cmp.Or(local(fields[k]), text(fields[k]))
		if fields[k] == nil || value == "" || value == "{}" || value == "[]" {
			value = "—"
		}
		b.WriteString(indent + fit(words(k), width) + "  " + value + "\n")
	}
	for _, k := range keys {
		if !nested(fields[k]) {
			continue
		}
		b.WriteString("\n" + indent + bold.Render(words(k)) + "\n")
		if object, ok := fields[k].(map[string]any); ok {
			writeDetails(b, object, indent+"  ")
			continue
		}
		for i, item := range fields[k].([]any) {
			if i > 0 {
				b.WriteString("\n")
			}
			if object, ok := item.(map[string]any); ok {
				writeDetails(b, object, indent+"  ")
			} else {
				b.WriteString(indent + "  " + text(item) + "\n")
			}
		}
	}
}

// statusColour is the style of a row in this state: failed, degraded and missing red, waiting yellow, switched off grey, anything else plain.
func statusColour(status string) lipgloss.Style {
	switch status {
	case "FAILED", "STATUS_FAILED", "STATUS_DEGRADED", "DEGRADED", "MISSING", "AT RISK":
		return lipgloss.NewStyle().Foreground(statusRed)
	case "QUEUED", "IN_PROGRESS", "STATUS_PENDING", "INVITED", "ATTENTION":
		return lipgloss.NewStyle().Foreground(statusYellow)
	case "DISABLED", "INACTIVE", "PAUSED":
		return lipgloss.NewStyle().Foreground(statusGrey)
	}
	return lipgloss.NewStyle()
}

// cellText is the cell of column j of the row; the open project is marked with * on the screen where u uses a project.
func (m *Model) cellText(r Row, j int) string {
	s := &m.screen
	if j == 0 && s.view.Use && text(r["slug"]) == m.project {
		return m.cell(r, s.view.Columns[0]) + " *"
	}
	return m.cell(r, s.view.Columns[j])
}

// tableLines draws the column header and the rows from the offset on, window lines at most, each inner columns wide.
// The Extra columns are left out from the right until the table fits.
func (m *Model) tableLines(rows []Row, window, inner int) []string {
	s := &m.screen
	titles := make([]string, len(s.view.Columns))
	widths := make([]int, len(titles))
	cols := make([]int, len(titles))
	for i, c := range s.view.Columns {
		cols[i] = i
		titles[i] = c.Title
		if i == s.sortCol && s.desc {
			titles[i] += "▼"
		} else if i == s.sortCol {
			titles[i] += "▲"
		}
		widths[i] = lipgloss.Width(titles[i])
		for _, r := range rows {
			widths[i] = max(widths[i], lipgloss.Width(m.cellText(r, i)))
		}
		if !c.Wide {
			widths[i] = min(widths[i], 40)
		}
	}
	total := 2 + 2*(len(cols)-1)
	for _, w := range widths {
		total += w
	}
	for total > inner {
		last := len(cols) - 1
		for last >= 0 && !s.view.Columns[cols[last]].Extra {
			last--
		}
		if last < 0 {
			break
		}
		total -= widths[cols[last]] + 2
		cols = slices.Delete(cols, last, last+1)
	}
	for total > inner {
		widest := cols[0]
		for _, i := range cols {
			if widths[i] > widths[widest] {
				widest = i
			}
		}
		if widths[widest] <= 4 {
			break
		}
		widths[widest]--
		total--
	}

	head := "  "
	for _, i := range cols {
		head += fit(titles[i], widths[i]) + "  "
	}
	lines := []string{bold.Render(fit(head, inner))}
	for i := s.offset; i < min(s.offset+window-1, len(rows)); i++ {
		line := " "
		if i == s.cursor {
			line = ">"
		}
		if s.selected[m.rowKey(rows[i])] {
			line += "*"
		} else {
			line += " "
		}
		style := lipgloss.NewStyle()
		for _, c := range s.view.Columns {
			if c.Status {
				style = statusColour(text(lookup(rows[i], c.Key)))
				break
			}
		}
		for _, j := range cols {
			line += fit(m.cellText(rows[i], j), widths[j]) + "  "
		}
		line = fit(line, inner)
		if i == s.cursor {
			style = style.Reverse(true)
		}
		lines = append(lines, style.Render(line))
	}
	return lines
}

// pairs is the filters as key=value, sorted by key; a filter that was typed as a name is shown as it was typed.
func pairs(filters, named map[string]string) []string {
	out := make([]string, 0, len(filters))
	for _, k := range slices.Sorted(maps.Keys(filters)) {
		out = append(out, cmp.Or(named[k], k+"="+filters[k]))
	}
	return out
}
