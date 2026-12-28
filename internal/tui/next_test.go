package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

// lastLine is the message line: the last line of the frame.
func lastLine(m *Model) string {
	lines := frameLines(m)
	return lines[len(lines)-1]
}

func TestNext_RunScheduleOffersItsHistory(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "schedules")
	require.NotContains(t, footer(m), "<v>")

	typ(m, "r")
	typ(m, "y")
	require.Contains(t, footer(m), "Done: run schedule")
	require.Contains(t, footer(m), "<v> View history")

	typ(m, "v")
	require.Contains(t, title(m), "Runs(shop/nightly)")
	require.True(t, platform.has("/project/shop/schedule/"+schedID+"/history", "", ""))

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Schedules(shop)")
	require.NotContains(t, footer(m), "<v>", "the screen was left")
}

func TestNext_RestoreOffersItsRestores(t *testing.T) {
	m, platform := startApp(t, "shop")
	goTo(m, "backups")

	typ(m, "r")
	typ(m, "y")
	require.Contains(t, footer(m), "Done: restore backup")
	require.Contains(t, footer(m), "<v> View restores")

	typ(m, "v")
	require.Contains(t, title(m), "Restores(")
	require.True(t, platform.has("/project/shop/restore", "backup_id", backupID))
}

func TestNext_StaysWhileTheCursorMoves(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "schedules")
	typ(m, "r")
	typ(m, "y")

	for _, key := range []string{"j", "k", "G", "g"} {
		typ(m, key)
		require.Contains(t, footer(m), "<v> View history", "after %s", key)
	}
	press(m, tea.KeyPgDown)
	require.Contains(t, footer(m), "<v> View history")
}

func TestNext_AnotherMessageTakesItsPlace(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "schedules")
	typ(m, "r")
	typ(m, "y")
	require.Contains(t, footer(m), "<v> View history")

	typ(m, ":backups nope")
	press(m, tea.KeyEnter)
	require.Contains(t, footer(m), `unknown project "nope"`)
	require.NotContains(t, footer(m), "<v>")

	typ(m, "j")
	require.NotContains(t, footer(m), "<v>")
	typ(m, "v")
	require.Contains(t, title(m), "Schedules(shop)", "v does nothing without an offer")
}

func TestNext_EndsWhenTheScreenIsLeft(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "schedules")
	typ(m, "r")
	typ(m, "y")
	require.Contains(t, footer(m), "<v> View history")

	goTo(m, "backups")
	require.Contains(t, title(m), "Backups(shop)")
	require.NotContains(t, footer(m), "<v>")
	typ(m, "v")
	require.Contains(t, title(m), "Backups(shop)", "v does nothing without an offer")
}

func TestNext_HiddenWhileAQuestionIsOpenAndBackAfter(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "schedules")
	typ(m, "r")
	typ(m, "y")

	typ(m, "p")
	require.NotContains(t, footer(m), "<v>", "v is typed, not used, while a question is open")
	typ(m, "n")
	require.Contains(t, footer(m), "<v> View history")
}

func TestNext_FailedActionOffersNothing(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) { f.failing["POST /project/shop/schedule/"+schedID+"/run"] = 500 })
	goTo(m, "schedules")

	typ(m, "r")
	typ(m, "y")
	require.NotContains(t, footer(m), "Done:")
	require.NotContains(t, footer(m), "<v>")
}

func TestNext_ActionThatEndedOnAnotherScreenOffersNothing(t *testing.T) {
	m, _ := startApp(t, "shop")
	goTo(m, "schedules")
	typ(m, "r")
	_, run := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	require.NotNil(t, run)

	goTo(m, "connections")
	send(m, run())

	require.Contains(t, title(m), "Connections(shop)")
	require.Contains(t, footer(m), "Done: run schedule")
	require.NotContains(t, footer(m), "<v>")
}

func TestNext_KeyIsNotCutOnANarrowScreen(t *testing.T) {
	m, _ := startApp(t, "shop")
	send(m, tea.WindowSizeMsg{Width: 24, Height: 24})
	goTo(m, "schedules")
	typ(m, "r")
	typ(m, "y")

	require.Contains(t, lastLine(m), "<v> View history")
	requireFits(t, m, 24, 24)
}

// withRejectedConnection makes the connection list say that the last check was rejected.
func withRejectedConnection(f *fake) {
	f.routes["/project/p/connection"] = list(fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"STATUS_DEGRADED","status_details":{"regions":{"status":"NOK","message":"denied"}}}`, connID))
}

func TestCheck_OpensTheConnectionPageWithTheNewResult(t *testing.T) {
	m, platform := startAppWith(t, "shop", withRejectedConnection)
	goTo(m, "connections")

	typ(m, "c")

	require.Contains(t, title(m), "Details(Connections/prod-aws)")
	require.Contains(t, frame(m), "prod-aws credentials were rejected")
	requests := platform.requests()
	checked := slices.IndexFunc(requests, func(r request) bool { return r.Path == "/project/shop/connection/"+connID+"/check" })
	require.GreaterOrEqual(t, checked, 0)
	require.True(t, slices.ContainsFunc(requests[checked+1:], func(r request) bool { return r.Path == "/project/shop/connection" }), "the connection is read again after the check")
	require.Empty(t, platform.changes())

	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Connections(shop)")
}

func TestCheck_FromItsPageOpensNoSecondOne(t *testing.T) {
	m, platform := startAppWith(t, "shop", withRejectedConnection)
	goTo(m, "connections")
	typ(m, "d")
	require.Contains(t, title(m), "Details(Connections/prod-aws)")

	typ(m, "c")

	require.True(t, platform.has("/project/shop/connection/"+connID+"/check", "", ""))
	require.Contains(t, title(m), "Details(Connections/prod-aws)")
	press(m, tea.KeyEscape)
	require.NotContains(t, title(m), "Details", "one Esc goes back to the table")
	require.Contains(t, title(m), "Connections(shop)")
}

func TestCheck_ThatFailsStaysOnTheTable(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) { f.failing["GET /project/shop/connection/"+connID+"/check"] = 503 })
	goTo(m, "connections")

	typ(m, "c")

	require.Contains(t, title(m), "Connections(shop)")
	require.NotContains(t, title(m), "Details")
	require.Contains(t, footer(m), "check connection")
}

// withNewConnection lists the connection the form saves next to the one that exists.
func withNewConnection(f *fake) {
	forms(f)
	f.routes["/project/p/connection"] = list(
		fmt.Sprintf(`{"id":%q,"name":"prod-aws","provider_kind":"aws","status":"AVAILABLE"}`, connID),
		savedBody,
	)
}

func TestForm_SavedConnectionOffersItsPage(t *testing.T) {
	m, _ := connectionsApp(t, withNewConnection)
	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keys")
	answer(m, "AKIA")
	typ(m, secret)
	enter(m)

	require.Contains(t, footer(m), "Done: created connection. Its access is being verified.")
	require.Contains(t, footer(m), "<v> View connection")

	typ(m, "v")
	require.Contains(t, title(m), "Details(Connections/prod)")
	require.Contains(t, frame(m), "Its access is being verified")
	press(m, tea.KeyEscape)
	require.Contains(t, title(m), "Connections(shop)")
}

func TestForm_SavedConnectionOfferFitsANarrowScreen(t *testing.T) {
	m, _ := connectionsApp(t, withNewConnection)
	send(m, tea.WindowSizeMsg{Width: 60, Height: 24})
	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keys")
	answer(m, "AKIA")
	typ(m, secret)
	enter(m)

	require.Contains(t, lastLine(m), "<v> View connection")
	require.Contains(t, lastLine(m), "…", "the message is cut, not the key")
	requireFits(t, m, 60, 24)
}

func TestForm_KeylessConnectionShowsItsReportThenOffersItsPage(t *testing.T) {
	m, _ := connectionsApp(t, withNewConnection)
	typ(m, "n")
	answer(m, "prod")
	answer(m, "aws")
	answer(m, "keyless")
	answer(m, roleARN)

	require.Contains(t, frame(m), "eu-west-1 reachable")
	require.NotContains(t, lastLine(m), "<v>", "v is typed or scrolled while the report is on show")

	press(m, tea.KeyEscape)
	require.Contains(t, footer(m), "Done: created connection")
	require.NotContains(t, footer(m), "being verified", "the form checked it already")
	require.Contains(t, footer(m), "<v> View connection")
}

func TestForm_ChangedConnectionOffersItsPageWithoutTheVerifyingNote(t *testing.T) {
	m, _ := connectionsApp(t, func(f *fake) {
		withNewConnection(f)
		f.routes["PUT /project/p/connection/"+connID] = fmt.Sprintf(`{"id":%q,"name":"renamed","provider_kind":"aws","status":"STATUS_OK"}`, connID)
	})
	typ(m, "e")
	backspaces(m, len("prod-aws"))
	answer(m, "renamed")
	enter(m)

	require.Contains(t, footer(m), "Done: updated connection")
	require.NotContains(t, footer(m), "being verified")
	require.Contains(t, footer(m), "<v> View connection")
}

func TestEmpty_SaysWhatToDo(t *testing.T) {
	empty := func(f *fake) {
		f.routes["/project/p/connection"] = list()
		f.routes["/project/p/schedule"] = list()
		f.routes["/project/p/resource"] = list()
		f.routes["/account/"+meID+"/token"] = list()
	}
	for screen, want := range map[string]string{
		"connections": "No connections here yet. Press n to add one.",
		"schedules":   "No schedules here yet. Press n to add one.",
		"tokens":      "No tokens here yet. Press n to add one.",
	} {
		t.Run(screen, func(t *testing.T) {
			m, _ := startAppWith(t, "shop", empty)
			goTo(m, screen)
			require.Contains(t, frame(m), want)
		})
	}

	t.Run("a screen with nothing to add keeps the plain text", func(t *testing.T) {
		m, _ := startAppWith(t, "shop", empty)
		goTo(m, "resources")
		require.Contains(t, frame(m), "No rows.")
		require.NotContains(t, frame(m), "Press n")
	})

	t.Run("a filter that matches nothing is not an empty project", func(t *testing.T) {
		m, _ := startAppWith(t, "shop", empty)
		goTo(m, "connections")
		typ(m, "/nothing")
		enter(m)
		require.Contains(t, frame(m), "No rows.")
		require.NotContains(t, frame(m), "Press n")
	})

	t.Run("without the permission to add", func(t *testing.T) {
		m, _ := startAppWith(t, "shop", func(f *fake) {
			empty(f)
			f.routes["/account"] = ownAccount("USER", `["project/view"]`)
		})
		goTo(m, "connections")
		require.Contains(t, frame(m), "No rows.")
		require.NotContains(t, frame(m), "Press n")
	})

	t.Run("in read-only mode", func(t *testing.T) {
		t.Setenv("TRUSTATTIC_READONLY", "1")
		m, _ := startAppWith(t, "shop", empty)
		goTo(m, "connections")
		require.Contains(t, frame(m), "No rows.")
		require.NotContains(t, frame(m), "Press n")
	})
}

func TestEmpty_HintFitsTheScreen(t *testing.T) {
	m, _ := startAppWith(t, "shop", func(f *fake) { f.routes["/project/p/connection"] = list() })
	goTo(m, "connections")
	for _, size := range [][2]int{{80, 24}, {40, 10}, {20, 6}} {
		send(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		requireFits(t, m, size[0], size[1])
	}
	require.True(t, strings.Contains(frame(m), "No ") || strings.Contains(frame(m), "…"))
}
