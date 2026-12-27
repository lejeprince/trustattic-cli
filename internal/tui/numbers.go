package tui

import (
	"slices"
	"strings"
)

// maxNumbers is how many projects have a key, 1 to 9.
const maxNumbers = 9

// project is a project the account can see.
type project struct{ Slug, Name string }

// keepNumbers is the numbered slugs after the project list was read; nil saved gives the first nine by name.
func keepNumbers(saved []string, projects []project) []string {
	if saved == nil {
		sorted := slices.SortedFunc(slices.Values(projects), func(a, b project) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		numbers := make([]string, 0, maxNumbers)
		for _, p := range sorted[:min(len(sorted), maxNumbers)] {
			numbers = append(numbers, p.Slug)
		}
		return numbers
	}
	numbers := slices.Clone(saved)
	for i, slug := range numbers {
		if !slices.ContainsFunc(projects, func(p project) bool { return p.Slug == slug }) {
			numbers[i] = ""
		}
	}
	return numbers
}

// giveNumber is the numbers with slug in them: it keeps its number, else takes the first free one, else replaces the last.
func giveNumber(numbers []string, slug string) []string {
	numbers = slices.Clone(numbers)
	switch free := slices.Index(numbers, ""); {
	case slices.Contains(numbers, slug):
	case free >= 0:
		numbers[free] = slug
	case len(numbers) < maxNumbers:
		numbers = append(numbers, slug)
	default:
		numbers[maxNumbers-1] = slug
	}
	return numbers
}
