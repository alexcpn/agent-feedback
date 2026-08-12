package contenthash

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func JSON(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}
