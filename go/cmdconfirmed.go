package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"topictree/internal/atomicfile"
)

func confirmedPath(storeDir string) string {
	return filepath.Join(storeDir, ".git", "topictree", "confirmed-commands")
}

func confirmedHas(storeDir, word string, v commandVersion) bool {
	confirmed, _ := readConfirmed(confirmedPath(storeDir))
	return confirmed[word][v.key()]
}

func confirmedAny(storeDir, word string) bool {
	confirmed, _ := readConfirmed(confirmedPath(storeDir))
	return len(confirmed[word]) != 0
}

func readConfirmed(path string) (map[string]map[string]bool, error) {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	confirmed := make(map[string]map[string]bool)
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		word, key := fields[0], fields[1]
		if confirmed[word] == nil {
			confirmed[word] = make(map[string]bool)
		}
		confirmed[word][key] = true
	}
	return confirmed, nil
}

// The caller holds the store lock across this read and write.
func confirmedAdd(storeDir, word string, v commandVersion) error {
	path := confirmedPath(storeDir)
	confirmed, err := readConfirmed(path)
	if err != nil {
		return err
	}
	if confirmed[word] == nil {
		confirmed[word] = make(map[string]bool)
	}
	confirmed[word][v.key()] = true

	var data strings.Builder
	for _, word := range slices.Sorted(maps.Keys(confirmed)) {
		for _, key := range slices.Sorted(maps.Keys(confirmed[word])) {
			fmt.Fprintf(&data, "%s %s\n", word, key)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	if err := atomicfile.Write(path, []byte(data.String()), 0o600); err != nil {
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	return nil
}
