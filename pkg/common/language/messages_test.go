package language

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var (
	// Texte für Belege, E-Mails, Dateien und die Konsole haben eine eigene Sprache oder bleiben deutsch.
	elsewhere = regexp.MustCompile(`invoice/internal/application/(sheet|pdf_|email_integration|layout_defaults|datev_format|datev_discount|bank_csv|einvoice_build)|document/internal/application/template_renderer|notification/internal/application/email_service|auth/cmd/|auth/internal/application/recovery|ai/internal/application/|common/einvoice/codes|customer/internal/application/shop_wording|/cmd/migrate/`)
	german    = regexp.MustCompile(`[äöüÄÖÜß„“]|(?i)\b(der|die|das|dem|den|des|ein|eine|einen|nicht|ist|sind|wird|wurde|werden|bitte|kein|keine|muss|darf|und|oder|bereits|fehlt|nur|mit|von|zu)\b`)
	letters   = regexp.MustCompile(`[A-Za-zäöüß]{2}`)
	sentence  = regexp.MustCompile(`^[A-ZÄÖÜ%„].*[a-zäöüß]`)
	noMessage = regexp.MustCompile(`(?i)\b(select|insert into|update|delete from|alter table)\b[\s\S]*\b(from|set|values|where|into)\b|<[a-z!/]`)
	makesText = regexp.MustCompile(`(?i)^(conflict|wrap|badcommand|badrequest|invalid|new|error|badprice|invalidproject|badperiod|missing|unavailable|bad|require|mailerror|logoerror)$`)
	silent    = regexp.MustCompile(`^(Msg|Msgf|Exec|Query|QueryRow|MustCompile|Println|Printf|Fatalf?)$`)
)

// fragments are put together or inserted at run time, so they cannot be found in the source code.
var fragments = []string{
	"Staffel ab %s: %s × %s = %s",
	"Fester Preis ab %s: %s",
	"Faktor ab %s: %s × Tagespreis %s = %s",
	"%s zum Wochenpreis: %s × %s = %s",
	"%s + %s × %s = %s",
	"%s × %s + %s × %s = %s",
	"%s × %s = %s",
	"%s %s für %d von %s",
	"Saisonzuschlag",
	"Saisonnachlass",
	"1 Tag",
	"%d Tage",
	"%d Tagen",
	"1 weiterer Tag",
	"%d weitere Tage",
	"1 Woche",
	"%d Wochen",
	"In diesem Lager",
	"Auf diesem Platz",
	"deaktivieren",
	"einem anderen Lager zuordnen",
	"einem Artikel",
	"%d Artikeln",
	"angenommen",
	"abgelehnt",
	"Angebot %s angenommen",
	"Angebot %s abgelehnt",
	"%s hat das Angebot %s. Nachricht: %s",
	"Angebot %s",
	"Rechnung %s",
	"Kundenrabatt: %s",
	"Von",
	"Bis",
}

// messages reads every text a person may get to see from the source code. Values in between become %s.
func messages(t *testing.T, root string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := filepath.ToSlash(path)
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.Contains(name, "/testutil/") || elsewhere.MatchString(name) {
			return nil
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		visit(file, "", func(text, call string) {
			if !letters.MatchString(verb.ReplaceAllString(text, "")) || noMessage.MatchString(text) || silent.MatchString(call) || !german.MatchString(text) && !(makesText.MatchString(call) && sentence.MatchString(text)) {
				return
			}
			if _, ok := found[text]; !ok {
				found[text] = name
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func visit(node ast.Node, call string, found func(text, call string)) {
	switch node := node.(type) {
	case *ast.ImportSpec, *ast.Field:
		return
	case *ast.BasicLit:
		if text, err := strconv.Unquote(node.Value); err == nil && node.Kind == token.STRING {
			found(text, call)
		}
		return
	case *ast.BinaryExpr:
		if text, ok := joined(node); ok {
			found(text, call)
			if !strings.Contains(text, "%s") {
				return
			}
		}
	case *ast.CallExpr:
		switch name := node.Fun.(type) {
		case *ast.Ident:
			call = name.Name
		case *ast.SelectorExpr:
			call = name.Sel.Name
		}
	}
	for _, child := range children(node) {
		// Teile einer Verkettung stehen schon im ganzen Text.
		if literal, ok := child.(*ast.BasicLit); ok && literal.Kind == token.STRING {
			if _, chain := node.(*ast.BinaryExpr); chain {
				continue
			}
		}
		if inner, ok := child.(*ast.BinaryExpr); ok && inner.Op == token.ADD {
			if outer, chain := node.(*ast.BinaryExpr); chain && outer.Op == token.ADD {
				for _, part := range children(inner) {
					if _, ok := part.(*ast.CallExpr); ok {
						visit(part, call, found)
					}
				}
				continue
			}
		}
		visit(child, call, found)
	}
}

func children(node ast.Node) (list []ast.Node) {
	ast.Inspect(node, func(child ast.Node) bool {
		if child == nil || child == node {
			return child == node
		}
		list = append(list, child)
		return false
	})
	return list
}

// joined reads "a" + b + "c" as one text.
func joined(node ast.Expr) (string, bool) {
	switch node := node.(type) {
	case *ast.BasicLit:
		text, err := strconv.Unquote(node.Value)
		return text, err == nil && node.Kind == token.STRING
	case *ast.BinaryExpr:
		if node.Op != token.ADD {
			return "", false
		}
		left, first := joined(node.X)
		right, second := joined(node.Y)
		if !first && !second {
			return "", false
		}
		if !first {
			left = "%s"
		}
		if !second {
			right = "%s"
		}
		return left + right, true
	}
	return "", false
}

// TestEveryMessageIsTranslated names what is missing. LANGUAGE_MISSING=<file> writes it as JSON,
// LANGUAGE_PRUNE=1 removes texts the source code no longer contains.
func TestEveryMessageIsTranslated(t *testing.T) {
	found := messages(t, "../..")
	if services := "../../../services"; len(found) > 0 {
		for text, name := range messages(t, services) {
			found[text] = name
		}
	}
	for _, text := range fragments {
		found[text] = "fragments"
	}
	entries, err := files.ReadDir("catalog")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		raw, err := files.ReadFile("catalog/" + entry.Name())
		texts := map[string]string{}
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &texts); err != nil {
			t.Fatal(err)
		}
		missing := map[string]string{}
		for text, name := range found {
			if texts[text] == "" {
				missing[text] = name
			}
		}
		for source, target := range texts {
			if a, b := places(source), places(target); !slices.Equal(a, b) {
				t.Errorf("%s: %q and %q have different places for values", entry.Name(), source, target)
			}
			if _, ok := found[source]; !ok && os.Getenv("LANGUAGE_PRUNE") != "" {
				delete(texts, source)
			}
		}
		if os.Getenv("LANGUAGE_PRUNE") != "" {
			write(t, "catalog/"+entry.Name(), texts)
		}
		if path := os.Getenv("LANGUAGE_MISSING"); path != "" {
			write(t, path, missing)
		}
		if len(missing) > 0 {
			t.Errorf("%s: %d messages are not translated", entry.Name(), len(missing))
			for text, name := range missing {
				if len(missing) <= 40 {
					t.Logf("%s: %q", name, text)
				}
			}
		}
	}
}

func places(text string) []string {
	list := verb.FindAllString(text, -1)
	for i := range list {
		if end := strings.IndexByte(list[i], ']'); end > 0 {
			list[i] = "%" + list[i][end+1:]
		}
	}
	slices.Sort(list)
	return list
}

func write(t *testing.T, path string, texts map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", " ")
	if err := encoder.Encode(texts); err != nil {
		t.Fatal(err)
	}
}
