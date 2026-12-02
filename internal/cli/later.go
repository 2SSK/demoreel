package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/2SSK/demoreel/internal/browser"
	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/jobs"
	"github.com/2SSK/demoreel/internal/mcpserver"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

func cmdAuth(g *globals) *cobra.Command {
	c := &cobra.Command{Use: "auth", Short: "Save a signed-in browser session for recording apps that need sign-in"}
	var o browser.ExportOptions
	export := &cobra.Command{
		Use:   "export",
		Short: "Open a browser, let a person sign in, and save the session (never a password)",
		Long: `Opens a visible browser at --url. Sign in as usual (SSO and 2FA work), then press Enter in the terminal
(or pass --wait-for-url to save automatically when the app's home page is reached). Cookies and localStorage are
saved to --out with owner-only permissions. Point the spec at it with:

  auth: { storageState: ./state.json }

Keep the file out of git. Session storage is not saved; tokens kept there must be passed in the URL.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out := g.out()
			if o.URL == "" {
				return &ExitError{Code: ExitFailed, Err: fmt.Errorf("--url is required")}
			}
			t := resolveTools()
			o.Chrome = t.Chrome
			o.Stdin = os.Stdin
			o.Log = func(s string) {
				if !out.json {
					out.printf("%s\n", s)
				}
			}
			res, err := browser.Export(cmd.Context(), o)
			if err != nil {
				return (&progress{o: out}).fail(err)
			}
			if out.json {
				out.jsonLine(res)
				return nil
			}
			out.printf("%s\n", out.ok(fmt.Sprintf("saved %s (%d cookies, %d origins with localStorage)", res.Path, res.Cookies, res.Origins)))
			if res.GitIgnored != nil && !*res.GitIgnored {
				out.printf("%s\n", out.warn("this file is inside a git work tree and is NOT ignored; add it to .gitignore"))
			}
			return nil
		},
	}
	export.Flags().StringVar(&o.URL, "url", "", "the app's sign-in or home URL")
	export.Flags().StringVar(&o.Out, "out", "state.json", "where to save the session")
	export.Flags().StringVar(&o.WaitForURL, "wait-for-url", "", "save automatically when the page URL matches this glob")
	c.AddCommand(export)
	return c
}

func cmdMCP(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server on stdio (for agents)",
		Long: `Run demoreel as an MCP server on stdio. Add it to Claude Code with:

  claude mcp add demoreel -- demoreel mcp

Tools: validate_spec, preview_slide, list_layouts, list_voices, build, build_status, cancel_build.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t := resolveTools()
			build.LowerPriority() // builds run in this process
			s := &mcpserver.Server{Tools: t, Jobs: jobs.NewManager(jobs.DefaultDir(), t, g.logger()), Version: Version,
				Preview: mcpPreview}
			return s.Run(cmd.Context())
		},
	}
}

func mcpPreview(ctx context.Context, s *spec.Spec, t *tools.Tools, idx int, out string, card bool) (derr.List, error) {
	res, err := Preview(ctx, s, t, idx, PreviewOptions{Out: out, At: -1, Card: card})
	if err != nil {
		return nil, err
	}
	return res.Warnings, nil
}
