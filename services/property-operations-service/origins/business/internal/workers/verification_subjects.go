package workers

// verificationSubjects are the results of checks that Handle accepts. They
// leave out what else verification-service announces, such as linked accounts.
func verificationSubjects(prefix string) (out []string) {
	for _, result := range []string{"submitted", "processing", "manual_review_required", "verified", "rejected", "expired"} {
		out = append(out, prefix+".verification."+result+".v1")
	}
	return out
}
