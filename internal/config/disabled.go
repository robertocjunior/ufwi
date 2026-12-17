package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// DisabledRule is a rule removed from ufw by "Disable" and kept here so it can
// be added back. Spec holds the ufw arguments; the display fields repeat what
// the rule list showed.
type DisabledRule struct {
	Spec      []string  `json:"spec"`
	Position  int       `json:"position"` // number it had (0 = append)
	To        string    `json:"to"`
	Action    string    `json:"action"`
	Direction string    `json:"direction"`
	From      string    `json:"from"`
	Comment   string    `json:"comment"`
	At        time.Time `json:"disabled_at"`
}

const (
	maxDisabledFile  = 256 << 10
	maxDisabledRules = 500
)

// DisabledPath returns the file that keeps the disabled rules.
func DisabledPath() string {
	d := StateDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "disabled.json")
}

// LoadDisabled reads the disabled rules. A missing file is an empty list.
// Entries are only data here: callers validate Spec before running it.
func LoadDisabled(path string) ([]DisabledRule, error) {
	if path == "" {
		return nil, nil
	}
	b, err := readRegularFile(path, maxDisabledFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rs []DisabledRule
	if err := json.Unmarshal(b, &rs); err != nil {
		return nil, err
	}
	if len(rs) > maxDisabledRules {
		rs = rs[:maxDisabledRules]
	}
	return rs, nil
}

// SaveDisabled writes the disabled rules atomically (file 0600, folder 0700).
func SaveDisabled(path string, rs []DisabledRule) error {
	if path == "" {
		return errors.New("config: no state folder")
	}
	if len(rs) > maxDisabledRules {
		return errors.New("config: too many disabled rules")
	}
	if rs == nil {
		rs = []DisabledRule{}
	}
	b, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(b, '\n'))
}
