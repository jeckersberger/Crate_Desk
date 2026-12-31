package database

import (
	"fmt"
	"regexp"
	"strings"
)

var dollarQuote = regexp.MustCompile(`^\$(?:[A-Za-z_][A-Za-z_0-9]*)?\$`)

// validateMigrationSQL rejects transaction/session control that would escape the
// runner's transaction or pinned schema. It skips PostgreSQL strings, identifiers,
// dollar-quoted function bodies and nested comments; it is not a SQL grammar check.
func validateMigrationSQL(sql string) error {
	statementStart := true
	for i := 0; i < len(sql); {
		switch {
		case strings.HasPrefix(sql[i:], "--"):
			end := strings.IndexByte(sql[i:], '\n')
			if end < 0 {
				return nil
			}
			i += end + 1
		case strings.HasPrefix(sql[i:], "/*"):
			i += 2
			depth := 1
			for i < len(sql) && depth > 0 {
				switch {
				case strings.HasPrefix(sql[i:], "/*"):
					depth++
					i += 2
				case strings.HasPrefix(sql[i:], "*/"):
					depth--
					i += 2
				default:
					i++
				}
			}
			if depth != 0 {
				return fmt.Errorf("unterminated SQL comment")
			}
		case sql[i] == '$':
			tag := dollarQuote.FindString(sql[i:])
			if tag == "" {
				i++
				continue
			}
			end := strings.Index(sql[i+len(tag):], tag)
			if end < 0 {
				return fmt.Errorf("unterminated dollar-quoted SQL body")
			}
			i += len(tag)*2 + end
		case sql[i] == '\'' || sql[i] == '"':
			quote := sql[i]
			escaped := quote == '\'' && i > 0 && (sql[i-1] == 'e' || sql[i-1] == 'E') && (i < 2 || !sqlWord(sql[i-2]))
			i++
			closed := false
			for i < len(sql) {
				if escaped && sql[i] == '\\' {
					i += 2
				} else if sql[i] == quote {
					i++
					if i < len(sql) && sql[i] == quote {
						i++
						continue
					}
					closed = true
					break
				} else {
					i++
				}
			}
			if !closed {
				return fmt.Errorf("unterminated SQL quote")
			}
		case sql[i] == ';':
			statementStart = true
			i++
		case sqlWord(sql[i]):
			start := i
			for i < len(sql) && sqlWord(sql[i]) {
				i++
			}
			if statementStart {
				keyword := strings.ToUpper(sql[start:i])
				switch keyword {
				case "BEGIN", "START", "COMMIT", "END", "ROLLBACK", "ABORT", "SAVEPOINT", "RELEASE", "PREPARE", "SET", "RESET", "DISCARD":
					return fmt.Errorf("%s is managed by the migration runner and cannot appear as a SQL statement", keyword)
				}
				statementStart = false
			}
		default:
			i++
		}
	}
	return nil
}

func sqlWord(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}
