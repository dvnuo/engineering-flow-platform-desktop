package hosttools

// CredentialMark stands where a run log took a credential out (runlog.go).
const CredentialMark = credentialMark

// ReadEnds is readEnds with the forms of secrets (runlog.go).
func ReadEnds(path string, max int, secrets ...string) []byte {
	return readEnds(path, max, credentialForms(secrets))
}
