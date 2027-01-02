package stores

import "strings"

// lowerEmail is the form in which emails are saved and looked up, so that capital letters make no
// difference. The database refuses any other form.
func lowerEmail(email string) string {
	return strings.ToLower(email)
}

func lowerEmails(emails []string) []string {
	lower := make([]string, len(emails))
	for i, email := range emails {
		lower[i] = lowerEmail(email)
	}
	return lower
}
