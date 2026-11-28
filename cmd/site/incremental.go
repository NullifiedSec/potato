package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type stage struct {
	Key     string            `json:"key"`
	Outputs map[string]string `json:"outputs"`
}
type generationState map[string]stage

const statePath = ".build/generation.json"

func fileDigest(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func loadState() generationState {
	b, err := os.ReadFile(statePath)
	if err != nil {
		return make(generationState)
	}
	var s generationState
	if json.Unmarshal(b, &s) != nil || s == nil {
		return make(generationState)
	}
	return s
}
func stageValid(s stage, key string, outputs []string) bool {
	if s.Key != key || len(s.Outputs) != len(outputs) {
		return false
	}
	for _, p := range outputs {
		digest, err := fileDigest(p)
		if err != nil || digest != s.Outputs[p] {
			return false
		}
	}
	return true
}
func runStage(state generationState, name, key string, outputs []string, build func() error) error {
	if stageValid(state[name], key, outputs) {
		fmt.Printf("generate: %s reused (%d verified artifacts)\n", name, len(outputs))
		return nil
	}
	fmt.Printf("generate: %s rebuilding (input or output changed)\n", name)
	if err := build(); err != nil {
		return err
	}
	s := stage{Key: key, Outputs: make(map[string]string, len(outputs))}
	for _, p := range outputs {
		digest, err := fileDigest(p)
		if err != nil {
			return err
		}
		s.Outputs[p] = digest
	}
	state[name] = s
	return nil
}
func toolDigest() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return fileDigest(path)
}
func saveState(s generationState) error {
	if err := os.MkdirAll(filepath.Dir(statePath), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(statePath, append(data, '\n'))
}

// Reject unknown outputs rather than shipping obsolete bytes through embed globs.
// home.html is a legacy unembedded fixture, deliberately preserved.
func validateGeneratedDirectory(dir string, outputs []string) error {
	expected := map[string]bool{"home.html": true}
	for _, p := range outputs {
		expected[filepath.Base(p)] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !expected[e.Name()] || !e.Type().IsRegular() {
			return fmt.Errorf("unexpected generated entry %q; inspect before release", e.Name())
		}
	}
	return nil
}
