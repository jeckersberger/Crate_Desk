package postgres

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func pageRange(page, perPage int) (limit, offset int) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	return perPage, (page - 1) * perPage
}
