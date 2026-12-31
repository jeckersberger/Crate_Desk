package application

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxReleaseNotes = 10
	maxNoteChanges  = 30
	maxChangeLength = 300
)

var (
	versionPattern = regexp.MustCompile(`^v?(\d{1,6})\.(\d{1,6})\.(\d{1,6})$`)
	headingPattern = regexp.MustCompile(`^## v?(\d{1,6}\.\d{1,6}\.\d{1,6})(?: \((\d{4}-\d{2}-\d{2})\))?$`)
)

// version is major.minor.patch.
type version [3]int

func parseVersion(text string) (version, bool) {
	match := versionPattern.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return version{}, false
	}
	var parsed version
	for i := range parsed {
		parsed[i], _ = strconv.Atoi(match[i+1])
	}
	return parsed, true
}

func (v version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

func (v version) newerThan(other version) bool {
	for i := range v {
		if v[i] != other[i] {
			return v[i] > other[i]
		}
	}
	return false
}

// releaseNotes reads the sections after the installed version up to the latest one.
// Without an installed version only the latest section is returned.
func releaseNotes(changelog string, installed *version, latest version) []ReleaseNote {
	notes := []ReleaseNote{}
	var current *ReleaseNote
	flush := func() {
		if current != nil && len(notes) < maxReleaseNotes {
			notes = append(notes, *current)
		}
		current = nil
	}
	for _, line := range strings.Split(changelog, "\n") {
		line = strings.TrimRight(line, " \r")
		if strings.HasPrefix(line, "## ") {
			flush()
			match := headingPattern.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			found, _ := parseVersion(match[1])
			wanted := found == latest
			if installed != nil {
				wanted = found.newerThan(*installed) && !found.newerThan(latest)
			}
			if wanted {
				current = &ReleaseNote{Version: found.String(), Date: match[2], Changes: []string{}}
			}
			continue
		}
		if change, ok := strings.CutPrefix(line, "- "); ok && current != nil && len(current.Changes) < maxNoteChanges {
			current.Changes = append(current.Changes, shorten(change))
		}
	}
	flush()
	return notes
}

func shorten(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > maxChangeLength {
		return string(runes[:maxChangeLength]) + "…"
	}
	return string(runes)
}
