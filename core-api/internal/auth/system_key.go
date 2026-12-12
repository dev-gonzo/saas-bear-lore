package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"strings"
)

// SystemKeyVerifier authenticates the dedicated background contextualization worker.
type SystemKeyVerifier struct{ keyHash [32]byte }

func NewSystemKeyVerifier(key string) *SystemKeyVerifier {
	return &SystemKeyVerifier{keyHash: sha256.Sum256([]byte(strings.TrimSpace(key)))}
}

func (v *SystemKeyVerifier) Verify(candidate string) bool {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return false
	}
	hash := sha256.Sum256([]byte(candidate))
	return subtle.ConstantTimeCompare(v.keyHash[:], hash[:]) == 1
}
