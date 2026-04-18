package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type savedState struct {
	Queue      []string      `json:"queue"`
	QueueIdx   int           `json:"queue_idx"`
	Position   time.Duration `json:"position"`
	BrowserDir string        `json:"browser_dir"`
	Speed      float64       `json:"speed"`
}

func statePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = os.Getenv("HOME")
	}
	return filepath.Join(home, ".local", "share", "bookbookbook", "state.json")
}

func saveState(s savedState) error {
	path := statePath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "state-*.json")
	if err != nil {
		return err
	}
	if err := json.NewEncoder(f).Encode(s); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	f.Close()
	return os.Rename(f.Name(), path)
}

func loadState() (savedState, bool) {
	data, err := os.ReadFile(statePath())
	if err != nil {
		return savedState{}, false
	}
	var s savedState
	if err := json.Unmarshal(data, &s); err != nil {
		return savedState{}, false
	}
	return s, true
}
