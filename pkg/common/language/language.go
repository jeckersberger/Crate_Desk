// Package language translates the German messages of the services. The source
// text is the key, so a message without a translation simply stays German.
package language

import (
	"cmp"
	"embed"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// A further language is one more file with the same keys.
//
//go:embed catalog/*.json
var files embed.FS

// Source is the language the messages are written in.
const Source = "de"

type pattern struct {
	match  *regexp.Regexp
	target string
}

type catalog struct {
	exact    map[string]string
	patterns []pattern
}

// verb finds the places a message is filled in at; a plain "100 % der" is not one.
var verb = regexp.MustCompile(`%(\[\d+\])?[-+#0]*\d*(\.\d+)?[sdvqwf]`)

var load = sync.OnceValue(func() map[string]catalog {
	catalogs := map[string]catalog{}
	entries, _ := files.ReadDir("catalog")
	for _, entry := range entries {
		raw, err := files.ReadFile("catalog/" + entry.Name())
		texts := map[string]string{}
		if err != nil || json.Unmarshal(raw, &texts) != nil {
			continue
		}
		catalogs[strings.TrimSuffix(entry.Name(), ".json")] = build(texts)
	}
	return catalogs
})

func build(texts map[string]string) catalog {
	loaded := catalog{exact: map[string]string{}}
	for source, target := range texts {
		if !verb.MatchString(source) {
			loaded.exact[strings.ReplaceAll(source, "%%", "%")] = strings.ReplaceAll(target, "%%", "%")
			continue
		}
		loaded.patterns = append(loaded.patterns, pattern{match: compile(source), target: target})
	}
	// Of several fitting patterns the one with the most fixed text is right.
	slices.SortFunc(loaded.patterns, func(a, b pattern) int {
		x, y := a.match.String(), b.match.String()
		return cmp.Or(len(y)-len(x), strings.Compare(x, y))
	})
	return loaded
}

func compile(source string) *regexp.Regexp {
	fixed := verb.Split(source, -1)
	for i := range fixed {
		fixed[i] = regexp.QuoteMeta(strings.ReplaceAll(fixed[i], "%%", "%"))
	}
	return regexp.MustCompile(`(?s)^` + strings.Join(fixed, `(.*?)`) + `$`)
}

// Known tells whether messages can be translated into the language.
func Known(code string) bool { _, ok := load()[code]; return ok }

// Translate returns the message in the wanted language, else unchanged.
func Translate(code, message string) string { return translate(load()[code], message, 3) }

func translate(texts catalog, message string, depth int) string {
	if target, ok := texts.exact[message]; ok {
		return target
	}
	if depth == 0 || message == "" {
		return message
	}
	for _, candidate := range texts.patterns {
		values := candidate.match.FindStringSubmatch(message)
		if values == nil {
			continue
		}
		next := 0
		return strings.ReplaceAll(verb.ReplaceAllStringFunc(candidate.target, func(found string) string {
			index := next
			next++
			if end := strings.IndexByte(found, ']'); end > 0 {
				index, _ = strconv.Atoi(found[2:end])
				index--
			}
			if index < 0 || index+1 >= len(values) {
				return ""
			}
			// Eingesetzte Teile sind oft selbst feste Texte, etwa der Name eines Feldes.
			return translate(texts, values[index+1], depth-1)
		}), "%%", "%")
	}
	return message
}

// From reads the language a client asked for. The interfaces send exactly the chosen one.
func From(r *http.Request) string {
	first, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	first, _, _ = strings.Cut(strings.TrimSpace(first), ";")
	if Known(first) {
		return first
	}
	if short, _, _ := strings.Cut(first, "-"); Known(short) {
		return short
	}
	return Source
}

// writer remembers the language, because the error helpers only see the writer.
type writer struct {
	http.ResponseWriter
	language string
}

func (w writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush keeps streamed answers working.
func (w writer) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }

// Middleware lets the error messages of a request appear in the language of the client.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := From(r); code != Source && r.Header.Get("Upgrade") == "" {
			w.Header().Add("Vary", "Accept-Language")
			w = writer{ResponseWriter: w, language: code}
		}
		next.ServeHTTP(w, r)
	})
}

// Of returns the language of the answer, also behind further wrappers.
func Of(w http.ResponseWriter) string {
	for {
		if own, ok := w.(writer); ok {
			return own.language
		}
		inner, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return Source
		}
		w = inner.Unwrap()
	}
}
