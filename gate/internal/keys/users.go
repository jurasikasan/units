package keys

import (
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Account is what a key's check needs of an account in Authelia's
// users.yml: that it is there, not disabled, and what Authelia would say of
// it beside its name.
type Account struct {
	Name        string
	DisplayName string
	Email       string
	Groups      []string
	Disabled    bool
}

// LoadUsers reads Authelia's users.yml, in whatever layout Authelia or
// gate-user left it. Names are lowercased, as Authelia's case-insensitive
// search takes them.
func LoadUsers(path string) (map[string]Account, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f struct {
		Users map[string]struct {
			DisplayName string   `yaml:"displayname"`
			Email       string   `yaml:"email"`
			Groups      []string `yaml:"groups"`
			Disabled    bool     `yaml:"disabled"`
		} `yaml:"users"`
	}
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	out := make(map[string]Account, len(f.Users))
	for name, u := range f.Users {
		n := strings.ToLower(name)
		out[n] = Account{Name: n, DisplayName: u.DisplayName, Email: u.Email, Groups: u.Groups, Disabled: u.Disabled}
	}
	return out, nil
}
