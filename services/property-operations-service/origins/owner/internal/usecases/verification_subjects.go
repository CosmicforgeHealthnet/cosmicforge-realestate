package usecases

import "slices"

// verificationSubjects are the results of checks. They leave out what else
// verification-service announces, such as linked accounts.
func verificationSubjects(prefix string) (out []string) {
	for event := range verificationEventStatus {
		out = append(out, prefix+"."+event)
	}
	slices.Sort(out)
	return out
}
