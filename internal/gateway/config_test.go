package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestInvalidConfiguration(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"duplicate":        func(c *Config) { c.Routes = append(c.Routes, c.Routes[0]) },
		"missing key":      func(c *Config) { c.Tenants[0].Key = "" },
		"invalid endpoint": func(c *Config) { c.Providers["primary"] = Backend{Kind: "mock", URL: "http://example.org"} },
		"unknown provider": func(c *Config) { c.Routes[0].Targets[0].Provider = "absent" },
		"unbounded":        func(c *Config) { c.Global = 0 },
		"incompatible":     func(c *Config) { c.Providers["primary"] = Backend{Kind: "openai", Key: "RELAY_API_KEY"} },
	} {
		t.Run(name, func(t *testing.T) {
			c := setup(t).Config
			change(&c)
			path := filepath.Join(t.TempDir(), "test.json")
			b, e := json.Marshal(c)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(path, b, 0600); e != nil {
				t.Fatal(e)
			}
			if _, err := Load(path); err == nil {
				t.Error("accepted configuration")
			}
		})
	}
}
