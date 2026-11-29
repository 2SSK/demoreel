package cli

import (
	"fmt"
	"net"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/2SSK/demoreel/internal/serve"
)

func cmdServe(g *globals) *cobra.Command {
	var port int
	var host string
	c := &cobra.Command{
		Use:   "serve [dir]",
		Short: "Serve an output folder with byte-range support (needed to seek the video)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o := g.out()
			dir := "out"
			if len(args) == 1 {
				dir = args[0]
			}
			addr := net.JoinHostPort(host, strconv.Itoa(port))
			return serve.Serve(cmd.Context(), dir, addr, func(url string) {
				if o.json {
					o.jsonLine(map[string]any{"url": url, "dir": dir})
					return
				}
				o.printf("%s\n%s\n", o.ok(fmt.Sprintf("serving %s at %s  (Range: on)", dir, url)), o.dim("Ctrl-C to stop"))
			})
		},
	}
	c.Flags().IntVar(&port, "port", 4173, "port")
	c.Flags().StringVar(&host, "host", "127.0.0.1", "interface to bind (use 0.0.0.0 to share on your network)")
	return c
}
