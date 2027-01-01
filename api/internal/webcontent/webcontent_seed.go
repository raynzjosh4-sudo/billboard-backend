package webcontent

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed seed_data.json
var embeddedSeedJSON []byte

var (
	seedOnce sync.Once
	seedData WebContentSeed
	seedErr  error
)

func DefaultSeed() (WebContentSeed, error) {
	seedOnce.Do(func() {
		seedErr = json.Unmarshal(embeddedSeedJSON, &seedData)
	})
	return seedData, seedErr
}
