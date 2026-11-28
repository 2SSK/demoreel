package browser

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

// StorageState is Playwright's storage-state format, so files from other tools work too.
type StorageState struct {
	Cookies []Cookie `json:"cookies"`
	Origins []Origin `json:"origins"`
}

// Cookie is one cookie.
type Cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	SameSite string  `json:"sameSite"`
}

// Origin holds one origin's localStorage.
type Origin struct {
	Origin       string      `json:"origin"`
	LocalStorage []NameValue `json:"localStorage"`
}

// NameValue is a localStorage entry.
type NameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// LoadStorageState reads a storage-state file. Its contents are never logged or copied.
func LoadStorageState(path string) (*StorageState, error) {
	b, err := os.ReadFile(path) //nolint:gosec // path from the spec
	if err != nil {
		return nil, fmt.Errorf("read storage state: %w", err)
	}
	var s StorageState
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("storage state is not valid JSON: %w", err)
	}
	return &s, nil
}

// Apply sets cookies on the page's browser context and arranges for localStorage to be filled before each
// matching origin's scripts run (entries the app has already set are left alone).
func (s *StorageState) Apply(page *rod.Page) error {
	var params []*proto.NetworkCookieParam
	for _, c := range s.Cookies {
		p := &proto.NetworkCookieParam{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Secure: c.Secure,
			HTTPOnly: c.HTTPOnly}
		if c.Expires > 0 {
			p.Expires = proto.TimeSinceEpoch(c.Expires)
		}
		switch strings.ToLower(c.SameSite) {
		case "strict":
			p.SameSite = proto.NetworkCookieSameSiteStrict
		case "lax":
			p.SameSite = proto.NetworkCookieSameSiteLax
		case "none":
			p.SameSite = proto.NetworkCookieSameSiteNone
		}
		params = append(params, p)
	}
	if len(params) > 0 {
		if err := (proto.NetworkSetCookies{Cookies: params}).Call(page); err != nil {
			return fmt.Errorf("set cookies: %w", err)
		}
	}
	if len(s.Origins) == 0 {
		return nil
	}
	data := map[string]map[string]string{}
	for _, o := range s.Origins {
		m := map[string]string{}
		for _, kv := range o.LocalStorage {
			m[kv.Name] = kv.Value
		}
		data[o.Origin] = m
	}
	js, _ := json.Marshal(data)
	script := `(() => { try { const d = ` + string(js) + `[location.origin]; if (!d) return;
		for (const k in d) if (localStorage.getItem(k) === null) localStorage.setItem(k, d[k]); } catch (e) {} })();`
	if _, err := page.EvalOnNewDocument(script); err != nil {
		return fmt.Errorf("prepare localStorage: %w", err)
	}
	return nil
}
