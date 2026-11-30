package spec

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Load reads the spec stored under dir, which is CoreDir seen from wherever the
// caller runs. Unknown keys fail: they are facts this package would drop.
func Load(dir string) (*Spec, error) {
	s := &Spec{}
	if err := readStrict(filepath.Join(dir, "api.json"), &s.API); err != nil {
		return nil, err
	}
	if err := readStrict(filepath.Join(dir, "icons.json"), &s.Icons); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "domains"))
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var domain Domain
		if err := readStrict(filepath.Join(dir, "domains", entry.Name()), &domain); err != nil {
			return nil, err
		}
		s.Domains = append(s.Domains, domain)
	}
	if len(s.Domains) == 0 {
		return nil, fmt.Errorf("no domains under %s: run `make fetch-spec`", dir)
	}
	slices.SortFunc(s.Domains, func(a, b Domain) int { return strings.Compare(a.Kind, b.Kind) })
	return s, nil
}

func readStrict(path string, into any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
