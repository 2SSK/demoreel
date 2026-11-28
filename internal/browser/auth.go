package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-rod/rod/lib/proto"

	"github.com/2SSK/demoreel/internal/chrome"
	"github.com/2SSK/demoreel/internal/derr"
)

// ExportOptions configure `demoreel auth export`.
type ExportOptions struct {
	Chrome     string
	URL        string
	Out        string
	WaitForURL string    // glob; when the page reaches it the session is saved (else wait for Enter)
	Stdin      io.Reader // where Enter is read from
	Log        func(string)
}

// ExportResult reports where the session went and whether it is safely git-ignored.
type ExportResult struct {
	Path       string `json:"path"`
	Cookies    int    `json:"cookies"`
	Origins    int    `json:"origins"`
	GitIgnored *bool  `json:"gitIgnored,omitempty"` // nil when not inside a git work tree
}

// Export opens a visible browser at URL, lets a person sign in, then saves cookies and localStorage as a storage
// state file (owner-only permissions). Passwords never pass through demoreel.
func Export(ctx context.Context, o ExportOptions) (*ExportResult, error) {
	br, err := chrome.Launch(ctx, chrome.Options{Bin: o.Chrome, Headless: false})
	if err != nil {
		return nil, err
	}
	defer br.Close()
	page, err := br.Browser.Page(proto.TargetCreateTarget{URL: o.URL})
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", o.URL, err)
	}
	if o.WaitForURL != "" {
		o.Log(fmt.Sprintf("Sign in in the browser window. Saving when the page reaches %s …", o.WaitForURL))
		re := globRegexp(o.WaitForURL)
		for {
			if info, err := page.Info(); err == nil && re.MatchString(info.URL) {
				break
			}
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("auth export: %w", ctx.Err())
			case <-time.After(500 * time.Millisecond):
			}
		}
		time.Sleep(time.Second) // let the app store its tokens
	} else {
		o.Log("Sign in in the browser window, then come back here and press Enter.")
		done := make(chan struct{})
		go func() {
			_, _ = bufio.NewReader(o.Stdin).ReadString('\n')
			close(done)
		}()
		select {
		case <-done:
		case <-ctx.Done():
			return nil, fmt.Errorf("auth export: %w", ctx.Err())
		}
	}
	cookies, err := proto.StorageGetCookies{}.Call(br)
	if err != nil {
		return nil, fmt.Errorf("read cookies: %w", err)
	}
	var st StorageState
	for _, c := range cookies.Cookies {
		st.Cookies = append(st.Cookies, Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
			Expires: float64(c.Expires), HTTPOnly: c.HTTPOnly, Secure: c.Secure, SameSite: string(c.SameSite)})
	}
	pages, _ := br.Pages()
	seen := map[string]bool{}
	for _, p := range pages {
		r, err := p.Eval(`() => ({ origin: location.origin, items: Object.keys(localStorage).map(k => [k, localStorage.getItem(k)]) })`)
		if err != nil {
			continue
		}
		origin := r.Value.Get("origin").Str()
		if origin == "" || origin == "null" || seen[origin] {
			continue
		}
		seen[origin] = true
		o := Origin{Origin: origin}
		for _, kv := range r.Value.Get("items").Arr() {
			pair := kv.Arr()
			if len(pair) == 2 {
				o.LocalStorage = append(o.LocalStorage, NameValue{Name: pair[0].Str(), Value: pair[1].Str()})
			}
		}
		st.Origins = append(st.Origins, o)
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.MkdirAll(filepath.Dir(o.Out), 0o750); err != nil {
		return nil, fmt.Errorf("auth export: %w", err)
	}
	if err := os.WriteFile(o.Out, b, 0o600); err != nil {
		return nil, fmt.Errorf("write storage state: %w", err)
	}
	_ = os.Chmod(o.Out, 0o600)
	res := &ExportResult{Path: o.Out, Cookies: len(st.Cookies), Origins: len(st.Origins), GitIgnored: gitIgnored(ctx, o.Out)}
	if len(st.Cookies) == 0 && len(st.Origins) == 0 {
		return res, derr.New(derr.SpecFileMissing, "no cookies or localStorage were found").
			WithHint("Make sure you finished signing in before pressing Enter.")
	}
	return res, nil
}

// gitIgnored reports whether path is ignored by git (nil when not in a work tree or git is missing).
func gitIgnored(ctx context.Context, path string) *bool {
	if _, err := exec.LookPath("git"); err != nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, "git", "check-ignore", "-q", filepath.Base(path)) //nolint:gosec // fixed command
	cmd.Dir = filepath.Dir(path)
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		t := true
		return &t
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		f := false
		return &f
	}
	return nil // 128: not a git repository
}

func globRegexp(glob string) *regexp.Regexp {
	parts := strings.Split(glob, "*")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$")
}
