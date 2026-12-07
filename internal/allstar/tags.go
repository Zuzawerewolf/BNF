package allstar

import (
	"regexp"
	"strings"
)

// TagOrder é a ordem dos filtros na página. O id vai no HTML; o nome é o que a pessoa lê.
var TagOrder = []struct {
	ID, Label string
}{
	{"ace", "ACE"},
	{"4k", "4K"},
	{"clutch", "Clutch"},
	{"teamkill", "Team kill"},
	{"knife", "Faca"},
	{"flash", "Team flash"},
	{"noscope", "No scope"},
	{"wallbang", "Wallbang"},
}

var tagWords = []struct {
	id   string
	word *regexp.Regexp
}{
	{"ace", regexp.MustCompile(`(?i)(^|[^a-z0-9])ace([^a-z0-9]|$)`)},
	{"4k", regexp.MustCompile(`(?i)(^|[^a-z0-9])[45]k([^a-z0-9]|$)`)},
	{"clutch", regexp.MustCompile(`(?i)clutch|1v[1-5]`)},
	{"teamkill", regexp.MustCompile(`(?i)team[ -]?kill`)},
	{"knife", regexp.MustCompile(`(?i)(^|[^a-z0-9])(knife|faca)([^a-z0-9]|$)`)},
	{"flash", regexp.MustCompile(`(?i)team[ -]?flash`)},
	{"noscope", regexp.MustCompile(`(?i)no[ -]?scope`)},
	{"wallbang", regexp.MustCompile(`(?i)wall[ -]?bang`)},
}

// TagsFrom lê o título. O Allstar quase sempre escreve a jogada ali.
func TagsFrom(title string) []string {
	var out []string
	for _, spec := range tagWords {
		if spec.word.MatchString(title) {
			out = append(out, spec.id)
		}
	}
	return out
}

func AddTag(tags []string, id string) []string {
	if id == "" {
		return tags
	}
	for _, t := range tags {
		if t == id {
			return tags
		}
	}
	return append(tags, id)
}

func HasTag(tags []string, id string) bool {
	for _, t := range tags {
		if t == id {
			return true
		}
	}
	return false
}

// JoinTags junta as marcas do clipe com as que o título revela.
func JoinTags(title string, tags []string) string {
	seen := map[string]bool{}
	var out []string
	for _, t := range append(append([]string{}, tags...), TagsFrom(title)...) {
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return strings.Join(out, " ")
}
