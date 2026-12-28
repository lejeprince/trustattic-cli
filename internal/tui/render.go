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
)

var (
	bold    = lipgloss.NewStyle().Bold(true)
	faint   = lipgloss.NewStyle().Faint(true)
	reverse = lipgloss.NewStyle().Reverse(true)
)

const help = ` :       go to a screen, such as :projects; :backups shop opens it in that project; tab completes
 /       filter the loaded rows; /key=value filters in the API; /connection=name filters by a name
 1-9     switch to the numbered project and stay on the same kind of screen
 u       on the projects screen: use the project under the cursor
 Enter   open what is under the row, or its details
 d       the details page of the row; Tab and Shift-Tab move over its links, Enter follows one, Esc goes back
 o       the connection of the row
 v       open what comes next, when the message offers it: the runs of a schedule, the restores of a backup, a saved connection
 y       the row as YAML
 s, S    sort by the next column, reverse the order
 Space   select the row; an action then works on all selected rows
 Esc     back, or clear the selection and the filter
 r, p    run or restore, pause or resume the row
 c       check a connection, copy a backup to a bucket
 n, e    new item, edit the row; on a schedule e edits it as YAML in $EDITOR (members: i invites, l leaves)
 ctrl+d  delete, remove or revoke the row
 ctrl+r  refresh now
 ctrl+e  show or hide the header
 ?       this help
 :q      quit (ctrl+c too)`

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
	return fieldCell(r, c)
}

// fieldCell is the field of the row at the key of the column, made readable: a status without its prefix, the last part of a cloud id, a time in local time.
func fieldCell(r Row, c Column) string {
	full := text(lookup(r, c.Key))
	switch {
	case c.Status:
		return strings.TrimPrefix(full, "STATUS_")
	case c.ProviderID:
		return cmp.Or(full[strings.LastIndexAny(full, ":/")+1:], "unknown")
	}
	if at, err := time.Parse(time.RFC3339, full); err == nil {
		return at.Local().Format("2006-01-02 15:04")
	}
	return full
}

// details is a row as `key: value` lines, sorted by key.
func details(r Row) string {
	lines := make(map[string]string, len(r))
	for k, v := range r {
		lines[clean(k)] = text(v)
		if at, err := time.Parse(time.RFC3339, text(v)); err == nil {
			lines[clean(k)] = at.Local().Format("2006-01-02 15:04:05 MST")
		}
	}
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(lines)) {
		fmt.Fprintf(&b, "%s: %s\n", k, lines[k])
	}
	return b.String()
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
