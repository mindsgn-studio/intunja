package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// App color tokens. Standard surfaces, text and borders use only these colors.
var (
	appLightTheme = buildLightTheme()
	appDarkTheme  = buildDarkTheme()
)

func buildLightTheme() *ui.Theme {
	t := ui.LightTheme()
	primary := s.Hex("#1B2CC1")
	secondary := s.Hex("#7692FF")
	text := s.Hex("#091540")
	t.Background = s.Hex("#F4F7FF")
	t.Surface = s.Hex("#FFFFFF")
	t.SurfaceHover = s.Hex("#EAF0FF")
	t.SurfacePressed = primary.Alpha(0.12)
	t.Border = s.Hex("#DCE5FA")
	t.BorderStrong = s.Hex("#536487")
	t.Text = text
	t.TextMuted = s.Hex("#536487")
	t.Accent = primary
	t.AccentHover = primary.Mix(secondary, 0.18)
	t.AccentPressed = primary.Mix(text, 0.2)
	t.AccentText = s.Hex("#FFFFFF")
	t.InactiveAccent = s.Hex("#536487")
	t.Danger = s.Hex("#E5484D")
	t.Warning = s.Hex("#E08600")
	t.Success = s.Hex("#18A957")
	t.Selection = primary.Alpha(0.25)
	t.Focus = primary.Alpha(0.55)
	t.Scrollbar = s.Hex("#536487").Alpha(0.35)
	t.Inverse = text
	t.InverseText = s.Hex("#FFFFFF")
	return t
}

func buildDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	accent := s.Hex("#7692FF")
	bg := s.Hex("#091540")
	t.Background = bg
	t.Surface = s.Hex("#101D4A")
	t.SurfaceHover = s.Hex("#172653")
	t.SurfacePressed = accent.Alpha(0.35)
	t.Border = s.Hex("#293B70")
	t.BorderStrong = s.Hex("#ABD2FA")
	t.Text = s.Hex("#FFFFFF")
	t.TextMuted = s.Hex("#ABD2FA")
	t.Accent = accent
	t.AccentHover = s.Hex("#ABD2FA")
	t.AccentPressed = accent.Mix(bg, 0.25)
	t.AccentText = bg
	t.InactiveAccent = s.Hex("#536487")
	t.Danger = s.Hex("#FF5A52")
	t.Warning = s.Hex("#FFB23E")
	t.Success = s.Hex("#34D27B")
	t.Selection = accent.Alpha(0.4)
	t.Focus = accent.Alpha(0.65)
	t.Scrollbar = s.Hex("#ABD2FA").Alpha(0.35)
	t.Inverse = s.Hex("#F4F7FF")
	t.InverseText = bg
	return t
}
