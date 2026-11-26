// Package rec holds the data a browser recording produces (shared by the recorder and the orchestrator).
package rec

import (
	"github.com/2SSK/demoreel/internal/edit"
)

// Version changes whenever recording output changes; it is part of cache keys.
const Version = 1

// Result is a finished recording.
type Result struct {
	Frames       []edit.Frame `json:"frames"` // paths relative to the recording dir
	Marks        []edit.Mark  `json:"marks"`
	FinalURL     string       `json:"finalUrl"`
	ScreenshotAt float64      `json:"screenshotAt,omitempty"`
	Start        float64      `json:"start"` // clip window start (recording clock)
	End          float64      `json:"end"`   // clip window end
	DroppedGaps  [][2]float64 `json:"droppedGaps,omitempty"`
}
