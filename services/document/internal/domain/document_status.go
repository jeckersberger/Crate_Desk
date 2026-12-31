package domain

// Document statuses. "signed" records that a signed copy exists (usually added
// as an attachment); it is not an electronic signature.
const (
	StatusDraft     = "draft"
	StatusGenerated = "generated"
	StatusSent      = "sent"
	StatusSigned    = "signed"
	StatusArchived  = "archived"
)

var documentTransitions = map[string][]string{
	StatusDraft:     {StatusGenerated, StatusArchived},
	StatusGenerated: {StatusDraft, StatusSent, StatusArchived},
	StatusSent:      {StatusSigned, StatusArchived},
	StatusSigned:    {StatusArchived},
}

// CanChangeStatus reports whether a document may move from one status to another.
func CanChangeStatus(from, to string) bool {
	for _, allowed := range documentTransitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}
