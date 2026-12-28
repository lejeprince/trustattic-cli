// Package tui is the full-screen app: one table at a time, over the same API
// the commands use. A screen is a View; the model draws and refreshes it.
package tui

import (
	"context"
	"strings"

	"github.com/trustattic/trustattic-cli/internal/action"
)

// Row is one API object as returned, so fields newer than the CLI still show in details and YAML.
type Row map[string]any

// lookup is the field of a row at a dotted path, such as account.name.
func lookup(r Row, key string) any {
	var v any = map[string]any(r)
	for _, k := range strings.Split(key, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// Column is one table column.
type Column struct {
	Title string
	// Key is the field of the row, and the order_field the API sorts by.
	Key string
	// Status marks a status: coloured, with the word always printed.
	Status bool
	// ProviderID marks an id of the customer's cloud: only its last part is printed, unknown when it is empty.
	ProviderID bool
	// NoSort is set where the API does not sort by Key.
	NoSort bool
	// Wide is set for the column that holds the text of the row: it is not cut at 40 characters.
	Wide bool
	// Extra is set for a column that is hidden, from the right, until the table fits; the details always have it.
	Extra bool
	// Cell is what the column prints when it is not the field at Key: a name, a count or a short sentence made from the row.
	Cell func(m *Model, r Row) string
}

// Query is what one request for a page asks.
type Query struct {
	// Project is the slug of the project the screen is in; empty when none is open.
	Project    string
	Page       int
	PerPage    int
	OrderField string
	Desc       bool
	// Filters are the API's own filters, from `/key=value`.
	Filters map[string]string
}

// Page is one answer: the rows and how many exist in all.
type Page struct {
	Rows  []Row
	Total int
}

// Target is what Enter opens on a row: a screen and the filters it keeps while it is open.
type Target struct {
	Screen string
	// Name is the name of the row it was opened from, shown in the title.
	Name string
	// Select is the id of the row the cursor starts on.
	Select string
	// Project is set when opening the screen changes the project.
	Project string
	Scope   map[string]string
}

// Field is one question of a form.
type Field struct {
	Prompt   string
	Required bool
	// Initial is the answer the form starts with, from the row; nil starts empty.
	Initial func(r Row) string
}

// RowAction is a key that runs an action on the row under the cursor.
type RowAction struct {
	Key string
	// Label is the verb the footer and the question use; Noun is what the row is.
	Label, Noun string
	Action      action.Action
	// Changes is set when the action changes something, so read-only mode refuses it.
	Changes bool
	// Advanced offers the optional fields of the action at its question.
	Advanced bool
	// Create is set when the action needs no row: Run gets the scope and the filters the screen shows as its row.
	Create bool
	// Form asks these fields one by one and runs the action after the last one; Run gets the answers in order, empty for a field left blank.
	Form []Field
	// Copy is set when the report is a secret shown once: c copies it.
	Copy bool
	// Instead is the id of the action offered when the API refuses this one because the schedule has run.
	Instead string
	// Then is what v does after the action worked, as the message says it: it opens what Enter opens on the row. Empty offers nothing.
	Then string
	// Page is set when the page of the row opens after the action worked, so the person sees its new state.
	Page bool
	// Unavailable is why the action does not fit the row; empty when it does.
	Unavailable func(r Row) string
	// Run does the action in the project. The text it returns is shown as the report; empty shows a short message.
	Run func(ctx context.Context, project string, r Row, fields []string) (string, error)
}

// View is a screen: a kind of resource, its columns and how to load a page of it.
type View struct {
	// Name is what `:name` goes to.
	Name  string
	Title string
	// Global is set for a screen that belongs to no project.
	Global bool
	// Short is the short name `:` accepts, such as conn.
	Short string
	// Parent is the screen a project switch falls back to when this one needs a row of it.
	Parent string
	// Use is set when u makes the project under the cursor the open one; that project is marked with *.
	Use bool
	// OpenLabel is what Enter opens, as the key menu says it; empty shows Details.
	OpenLabel string
	Columns   []Column
	// Joins are the names the table and the details of the screen show.
	Joins []Join
	// ByName are the filters that take a name: the key typed, the kept list it is looked up in and the API filter the ids go to.
	ByName map[string]Join
	// Order is the field the first load is ordered by, newest first, until the person sorts.
	Order string
	// Connection is the id of the connection of a row, for o; empty when the row has none.
	Connection func(m *Model, r Row) string
	// Action is the id of the action in action.All that the screen shows.
	Action string
	// ID is the field of a row that identifies it; "id" when empty.
	ID string
	// Actions are the keys that act on the row under the cursor.
	Actions []RowAction
	// Filters are the keys `/key=value` accepts.
	Filters []string
	Fetch   func(ctx context.Context, q Query) (Page, error)
	// Open is what Enter opens on a row; nil when the row has no children and Enter shows its details.
	Open func(r Row) Target
	// Form is the form that n opens empty and e opens on the row; nil when the screen has none.
	Form *Form
	// Edit is what e does on the row, as a YAML document in $EDITOR; nil when e is the form's or nothing.
	Edit *YAMLEdit
}
