package ids

import (
	"crypto/rand"
	"encoding/hex"
)

func New(prefix string) string {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(random)
}
