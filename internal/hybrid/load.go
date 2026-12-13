package hybrid

import (
	"encoding/json"
	"fmt"
	"os"
)

// LoadRequests reads the benchmark file and validates its shape. The router
// itself does not care about Kind, but a malformed contract would silently
// weaken every check, so it is rejected up front.
func LoadRequests(path string) ([]Request, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var reqs []Request
	if err := json.Unmarshal(data, &reqs); err != nil {
		return nil, fmt.Errorf("разбор %s: %w", path, err)
	}
	if len(reqs) == 0 {
		return nil, fmt.Errorf("%s: пустой список запросов", path)
	}
	seen := map[string]bool{}
	for i := range reqs {
		r := &reqs[i]
		if r.ID == "" {
			return nil, fmt.Errorf("запрос #%d без id", i+1)
		}
		if seen[r.ID] {
			return nil, fmt.Errorf("повторяющийся id %q", r.ID)
		}
		seen[r.ID] = true
		if r.Prompt == "" {
			return nil, fmt.Errorf("%s: пустой prompt", r.ID)
		}
		switch r.Contract.Type {
		case "numeric", "contains", "json", "regex", "text", "":
		default:
			return nil, fmt.Errorf("%s: неизвестный контракт %q", r.ID, r.Contract.Type)
		}
	}
	return reqs, nil
}
