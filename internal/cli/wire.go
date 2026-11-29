package cli

import (
	"github.com/2SSK/demoreel/internal/browser"
	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/player"
	"github.com/2SSK/demoreel/internal/pptx"
)

// Outputs and recorders plug into the orchestrator here (they import build, so build can't import them).
func init() {
	build.DefaultHooks.Player = player.Hook
}

func init() {
	build.DefaultHooks.PPTX = pptx.Hook
}

func init() {
	build.DefaultHooks.Record = browser.Hook
	PreviewBrowser = browser.Preview
}
