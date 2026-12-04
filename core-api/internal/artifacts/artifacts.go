package artifacts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"
)

const MaxUploadBytes int64 = 25 * 1024 * 1024

func StorageKey(tenantID, artifactID string, version int) (string, error) {
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(artifactID) == "" || version < 1 {
		return "", fmt.Errorf("invalid artifact address")
	}
	return path.Join("tenants", tenantID, "artifacts", artifactID, fmt.Sprintf("v%d", version)), nil
}
func SHA256(contents []byte) string {
	sum := sha256.Sum256(contents)
	return hex.EncodeToString(sum[:])
}
