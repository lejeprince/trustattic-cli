package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKeepNumbers(t *testing.T) {
	ten := make([]project, 10)
	for i := range ten {
		ten[i] = project{Slug: string(rune('a' + i)), Name: string(rune('a' + i))}
	}
	for _, tc := range []struct {
		name     string
		saved    []string
		projects []project
		want     []string
	}{
		{"first start sorts by name, ignoring case", nil, []project{{"b", "b"}, {"a", "A"}, {"c", "c"}}, []string{"a", "b", "c"}},
		{"first start takes nine", nil, ten, []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}},
		{"a gone project frees its number", []string{"a", "gone", "c"}, []project{{"a", "a"}, {"c", "c"}, {"new", "new"}}, []string{"a", "", "c"}},
		{"saved numbers never move", []string{"c", "a"}, []project{{"a", "a"}, {"b", "b"}, {"c", "c"}}, []string{"c", "a"}},
		{"no project at all", nil, nil, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, keepNumbers(tc.saved, tc.projects))
		})
	}
}

func TestGiveNumber(t *testing.T) {
	nine := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	for _, tc := range []struct {
		name    string
		numbers []string
		slug    string
		want    []string
	}{
		{"takes the first free number", []string{"a", "", "c"}, "d", []string{"a", "d", "c"}},
		{"keeps the number it has", []string{"a", "b"}, "b", []string{"a", "b"}},
		{"appends while there is room", []string{"a", "b"}, "c", []string{"a", "b", "c"}},
		{"replaces the ninth when all are taken", nine, "new", []string{"a", "b", "c", "d", "e", "f", "g", "h", "new"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := append([]string(nil), tc.numbers...)
			require.Equal(t, tc.want, giveNumber(tc.numbers, tc.slug))
			require.Equal(t, before, tc.numbers, "the argument is not changed")
		})
	}
}

func TestKeepNumbers_DoesNotChangeItsArgument(t *testing.T) {
	saved := []string{"a", "gone"}
	keepNumbers(saved, []project{{"a", "a"}})
	require.Equal(t, []string{"a", "gone"}, saved)
}
