package tools

import "strconv"

// EncodeThreads caps each ffmpeg encode; the build runs jobs/EncodeThreads encodes at once.
const EncodeThreads = 2

// VideoArgs are the H.264 parameters every chapter piece is encoded with. Identical parameters let the join stage
// concatenate pieces with a stream copy.
func VideoArgs(fps int) []string {
	return []string{"-c:v", "libx264", "-preset", "medium", "-crf", "20", "-pix_fmt", "yuv420p", "-profile:v", "high",
		"-r", strconv.Itoa(fps), "-g", strconv.Itoa(fps * 2), "-video_track_timescale", "90000",
		"-threads", strconv.Itoa(EncodeThreads)}
}

// AudioArgs are the AAC parameters for chapter audio.
func AudioArgs() []string {
	return []string{"-c:a", "aac", "-b:a", "160k", "-ar", "48000", "-ac", "2"}
}
