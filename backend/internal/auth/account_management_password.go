package auth

// Use exactly the verifier already used by password login.
func accountManagementPasswordOK(hash, password string) bool {
	return VerifyPassword(password, hash)
}
