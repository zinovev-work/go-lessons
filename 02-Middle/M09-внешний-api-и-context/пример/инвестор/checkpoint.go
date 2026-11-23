package feed

import (
	"encoding/json"
	"os"
)

// The exercise uses one writer and one local directory.
func writeState(path string, s state) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func readState(path string) (state, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return state{}, nil
	}
	if err != nil {
		return state{}, err
	}
	var s state
	err = json.Unmarshal(b, &s)
	return s, err
}
