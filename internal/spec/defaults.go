package spec

// Default values (docs/BS.md §2, docs/TRD.md §7.1).
const (
	DefaultProvider     = "kokoro"
	DefaultKokoroVoice  = "af_heart"
	DefaultPiperVoice   = "en_US-lessac-medium"
	DefaultElevenVoice  = "21m00Tcm4TlvDq8ikWAM" // ElevenLabs "Rachel"
	DefaultAccent       = "#7c3aed"
	DefaultFont         = "Inter"
	DefaultWidth        = 1600
	DefaultHeight       = 900
	DefaultFPS          = 30
	DefaultStepTimeout  = 30
	DefaultSentenceGap  = 0.35
	DefaultParagraphGap = 0.7
	DefaultLoudness     = -16
)

// DefaultTiming are the editing constants carried over from the hand-built reference demo.
var DefaultTiming = Timing{
	NarrationDelay: 0.4,
	Tail:           0.9,
	CardSeconds:    3.0,
	MaxWaitShown:   2.2,
	SpeedupTrigger: 1.35,
	SpeedupTarget:  1.15,
	MaxSpeedup:     1.8,
}

// ApplyDefaults fills unset fields in place.
func ApplyDefaults(s *Spec) {
	if s.SchemaVersion == 0 {
		s.SchemaVersion = 1
	}
	applyVoiceDefaults(&s.Voice)
	if len(s.Size) == 0 {
		s.Size = []int{DefaultWidth, DefaultHeight}
	}
	if s.FPS == 0 {
		s.FPS = DefaultFPS
	}
	if s.Theme.Accent == "" {
		s.Theme.Accent = DefaultAccent
	}
	if s.Theme.Font == "" {
		s.Theme.Font = DefaultFont
	}
	if s.Theme.Mode == "" {
		s.Theme.Mode = "light"
	}
	b := &s.Browser
	if b.ColorScheme == "" {
		b.ColorScheme = "light"
	}
	if b.Locale == "" {
		b.Locale = "en-US"
	}
	if b.StepTimeout == 0 {
		b.StepTimeout = DefaultStepTimeout
	}
	if b.Cursor == nil {
		t := true
		b.Cursor = &t
	}
	applyTimingDefaults(&s.Timing)
	if s.Output.Dir == "" {
		s.Output.Dir = "out"
	}
	if s.Output.Name == "" {
		s.Output.Name = "demo"
	}
	for i := range s.Chapters {
		if sl := s.Chapters[i].Slide; sl != nil {
			if sl.Layout == LayoutTitle && sl.Motif == "" {
				sl.Motif = "bars"
			}
			if sl.Direction == "" {
				sl.Direction = "LR"
			}
			if sl.Fit == "" {
				sl.Fit = "contain"
			}
		}
	}
}

func applyVoiceDefaults(v *Voice) {
	if v.Provider == "" {
		v.Provider = DefaultProvider
	}
	if v.Name == "" {
		switch v.Provider {
		case "piper":
			v.Name = DefaultPiperVoice
		case "elevenlabs":
			v.Name = DefaultElevenVoice
		default:
			v.Name = DefaultKokoroVoice
		}
	}
	if v.Speed == 0 {
		v.Speed = 1
	}
	if v.SentenceGap == 0 {
		v.SentenceGap = DefaultSentenceGap
	}
	if v.ParagraphGap == 0 {
		v.ParagraphGap = DefaultParagraphGap
	}
	if v.Loudness == 0 {
		v.Loudness = DefaultLoudness
	}
	if v.Stability == 0 {
		v.Stability = 0.5
	}
}

func applyTimingDefaults(t *Timing) {
	d := DefaultTiming
	set := func(p *float64, v float64) {
		if *p == 0 {
			*p = v
		}
	}
	set(&t.NarrationDelay, d.NarrationDelay)
	set(&t.Tail, d.Tail)
	set(&t.CardSeconds, d.CardSeconds)
	set(&t.MaxWaitShown, d.MaxWaitShown)
	set(&t.SpeedupTrigger, d.SpeedupTrigger)
	set(&t.SpeedupTarget, d.SpeedupTarget)
	set(&t.MaxSpeedup, d.MaxSpeedup)
}

// Width is the video width.
func (s *Spec) Width() int { return s.Size[0] }

// Height is the video height.
func (s *Spec) Height() int { return s.Size[1] }
