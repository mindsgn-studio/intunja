package desktop

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Toast kinds, as in Reacticx.
const (
	toastDefault = "default"
	toastSuccess = "success"
	toastError   = "error"
	toastInfo    = "info"
	toastWarning = "warning"
	toastLoading = "loading"
)

const (
	toastLifetime = 4 * time.Second
	toastWidth    = 380
	toastOffset   = 16
)

// Toast motion: a glide spring in, and a short fade/slide out.
var (
	toastEnterAnimation = ui.Animation{Spring: ui.SpringOptions{Damping: 32, Stiffness: 170, Mass: 1}}
	toastMotion         = ui.Animate(&ui.Transition{
		Animation:    toastEnterAnimation,
		Pose:         true,
		Opacity:      true,
		ExitDuration: 200 * time.Millisecond,
	})
	toastCardStyle = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12),
		s.Padding(14, 16), s.Radius(18),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 10, Blur: 20, Color: s.RGBA(0, 0, 0, 0.28)}),
		s.Width(s.Fill), s.MinWidth(0),
		s.Enter(s.X(28), s.Opacity(0)),
		s.Exit(s.X(28), s.Opacity(0)),
		toastMotion,
	)
	toastIconStyle    = s.Of(s.FontSize(20), s.NoShrink(true))
	toastContentStyle = s.Of(s.Grow(1), s.MinWidth(0), s.Gap(3))
	toastTitleStyle   = s.Of(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
	toastDescStyle    = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
	toastActionStyle  = s.Of(
		s.Padding(7, 13), s.Radius(10), s.BorderWidth(0), s.NoShrink(true),
		s.Background(s.Palette.Accent), s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)),
	)
	toastCloseStyle = s.Of(
		s.Width(22), s.Height(22), s.Radius(11), s.Padding(0), s.BorderWidth(0), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.FontSize(12),
		s.Background(s.Palette.SurfaceHover), s.Hover(s.Background(s.Palette.SurfacePressed)),
		s.TextColor(s.Palette.TextMuted),
	)
	toastInfoColor = s.LightDark(s.Hex("#7692FF"), s.Hex("#ABD2FA"))
)

// Toast icons (SVG, colored with the current text color).
var (
	toastCheckSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M8 12.5l2.6 2.6L16 9.5"/></svg>`))
	toastErrorSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M9 9l6 6M15 9l-6 6"/></svg>`))
	toastInfoSVG  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><circle cx="12" cy="12" r="9"/><path d="M12 11v5"/><circle cx="12" cy="7.6" r="1.2" fill="currentColor" stroke="none"/></svg>`))
	toastWarnSVG  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4l9 16H3z"/><path d="M12 9.5v4.5"/><circle cx="12" cy="17" r="1.1" fill="currentColor" stroke="none"/></svg>`))
	toastLoadSVG  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round"><circle cx="12" cy="12" r="9" stroke-opacity="0.25"/><path d="M12 3a9 9 0 019 9"/></svg>`))
	toastCloseSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M18 6L6 18M6 6l12 12"/></svg>`))
)

// toastQueue posts a toast to the window. Posting keeps external goroutines
// and tests outside UI handlers safe; the toast shows on the next frame.
func (a *Desktop) addToast(t ui.Toast) {
	if t.Timeout == 0 {
		t.Timeout = toastLifetime
	}
	c := a.ctx
	if c == nil {
		return
	}
	c.Post(func() { c.AddToast(t) })
}

func (a *Desktop) toast(kind, title string) {
	a.toastDesc(kind, title, "")
}

func (a *Desktop) toastDesc(kind, title, desc string) {
	a.addToast(ui.Toast{
		ID:          kind + "/" + title,
		Type:        kind,
		Title:       title,
		Description: desc,
	})
}

// toastViewport places toasts at the top right of the window.
func (a *Desktop) toastViewport(v ui.Element) {
	v.Style(
		s.Position(s.Absolute), s.Top(toastOffset), s.Right(toastOffset),
		s.Width(toastWidth), s.Gap(14), s.Align(s.End),
	)
}

// renderToast draws one toast in the Reacticx style.
func (a *Desktop) renderToast(t ui.ToastParts) {
	kind := t.Type
	if kind == "" {
		kind = toastDefault
	}
	t.Root.Style(toastCardStyle).Children(func() {
		icon, color := toastVisual(kind)
		if icon != nil {
			iconEl := ui.Icon(icon).Style(toastIconStyle, s.TextColor(color))
			if kind == toastLoading {
				spin := ui.Keyframes([]ui.Keyframe{
					{Value: 0},
					{At: 900 * time.Millisecond, Value: 360, Ease: ui.Linear},
				}, ui.KeyframeOptions{Repeat: ui.RepeatForever})
				iconEl.Style(ui.LivePose(ui.AnimatedPose{Rotate: spin}))
			}
		}
		ui.Column().Style(toastContentStyle).Children(func() {
			if t.Title != "" {
				ui.Text(t.Title).Style(toastTitleStyle)
			}
			if t.Description != "" {
				ui.Text(t.Description).Style(toastDescStyle)
			}
		})
		if t.Action != "" {
			t.ActionButton().Style(toastActionStyle).Children(func() {
				ui.Text(t.Action).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.AccentText))
			})
		}
		if kind != toastLoading {
			t.CloseButton().Style(toastCloseStyle).Children(func() {
				ui.Icon(toastCloseSVG).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		}
	})
}

func toastVisual(kind string) (*ui.SVG, s.Color) {
	switch kind {
	case toastSuccess:
		return toastCheckSVG, s.Palette.Success
	case toastError:
		return toastErrorSVG, s.Palette.Danger
	case toastWarning:
		return toastWarnSVG, s.Palette.Warning
	case toastInfo:
		return toastInfoSVG, toastInfoColor
	case toastLoading:
		return toastLoadSVG, s.Palette.TextMuted
	default:
		return nil, s.Color{}
	}
}
