package desktop

import (
	"log"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/mindsgn-studio/intunja/locales"
)

// The spotlight tour shows first-time users the main controls. It dims the
// window, cuts out the current control with a rounded ring and shows a
// callout card with Skip and Next/Done.

const (
	tourCardWidth   = 340
	tourCardHeight  = 196 // estimated height, used to place the card above or below the target
	tourCutoutPad   = 6
	tourCardMargin  = 16
	tourCardGap     = 14
	tourRingWidth   = 2
	tourNubSize     = 8
	tourNubMinInset = 24
)

type tourStep struct {
	title  func() string
	desc   func() string
	anchor func(*Desktop) ui.Element
}

// tourSteps are shown in order. Each anchor is a control in the main view.
var tourSteps = []tourStep{
	{
		title:  locales.TourTitleAddDownload,
		desc:   locales.TourDescAddDownload,
		anchor: func(a *Desktop) ui.Element { return a.tourAdd },
	},
	{
		title:  locales.TourTitleOpenTorrent,
		desc:   locales.TourDescOpenTorrent,
		anchor: func(a *Desktop) ui.Element { return a.tourTorrent },
	},
	{
		title:  locales.TourTitleFind,
		desc:   locales.TourDescFind,
		anchor: func(a *Desktop) ui.Element { return a.tourSearch },
	},
	{
		title:  locales.TourTitleCustomize,
		desc:   locales.TourDescCustomize,
		anchor: func(a *Desktop) ui.Element { return a.tourSettings },
	},
}

var (
	tourLayerStyle = s.Of(
		s.Position(s.Absolute), s.Left(0), s.Top(0),
		s.Width(s.Fill), s.Height(s.Fill),
	)
	tourCardStyle = s.Of(
		s.Position(s.Absolute), s.Width(tourCardWidth), s.Padding(16), s.Radius(20),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 16, Blur: 40, Color: s.RGBA(0, 0, 0, 0.28)}),
		s.Gap(10),
		s.Enter(s.Y(8), s.Opacity(0)),
		ui.Animate(&ui.Transition{
			Animation:    ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut},
			Opacity:      true,
			Pose:         true,
			ExitDuration: 120 * time.Millisecond,
		}),
	)
	tourStepLabelStyle = s.Of(
		s.FontSize(11), s.FontWeight(s.Semibold), s.LetterSpacing(0.8),
		s.TextColor(s.Palette.TextMuted),
	)
	tourTitleStyle   = s.Of(s.FontSize(20), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
	tourDescStyle    = s.Of(s.FontSize(13.5), s.TextColor(s.Palette.TextMuted))
	tourDotsStyle    = s.Of(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center))
	tourActionsStyle = s.Of(
		s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center),
		s.Justify(s.End), s.Width(s.Fill),
	)
	tourSkipStyle = s.Of(
		s.Padding(7, 14), s.Radius(12),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
	)
	tourNextStyle = s.Of(s.Padding(7, 16), s.Radius(12))
)

// spotlightTour draws the tour above the main view while tourOpen is true.
func (a *Desktop) spotlightTour() {
	ui.Show(a.tourOpen.Get, func() {
		ui.Overlay(func() {
			ui.Dynamic(func() { a.tourOverlay() })
		})
	})
}

func (a *Desktop) tourOverlay() {
	step := a.tourStep.Get()
	if step < 0 || step >= len(tourSteps) {
		return
	}
	size := a.ctx.Size().Get()
	hole := a.tourHole.Get()
	if hole.Empty() || size.Width <= 0 || size.Height <= 0 {
		return
	}
	cardX, cardY, nubX, below := placeTourCard(hole, size.Width, size.Height)
	radius := tourCutoutRadius(hole)

	ui.Box().Style(tourLayerStyle).
		HitTest(func(x, y float32, _ ui.Rect) bool {
			return !hole.Contains(ui.Point{X: x, Y: y})
		}).
		OnClick(func() {}).
		OverlayShortcut(0, ui.KeyEscape, a.skipTour).
		OverlayShortcut(0, ui.KeyEnter, a.nextTour).
		OverlayShortcut(0, ui.KeyRight, a.nextTour).
		OverlayShortcut(0, ui.KeyDown, a.nextTour).
		OverlayShortcut(0, ui.KeyLeft, a.prevTour).
		OverlayShortcut(0, ui.KeyUp, a.prevTour).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillPath(tourScrimPath(r, hole, radius), s.RGBA(8, 8, 8, 0.5))
			p.StrokePath(tourRoundRect(new(ui.Path), hole, radius), tourRingWidth, s.Palette.Danger)
		}).
		Children(func() {
			a.tourCard(step, cardX, cardY, nubX, below)
		})
}

func (a *Desktop) tourCard(step int, x, y, nubX float32, below bool) {
	def := tourSteps[step]
	last := step == len(tourSteps)-1
	nextLabel := locales.TourNext()
	if last {
		nextLabel = locales.TourDone()
	}
	ui.Column().Style(tourCardStyle, s.Left(x), s.Top(y)).
		DrawOver(func(p *ui.Painter, r ui.Rect) {
			tourNub(p, r, nubX, below)
		}).
		Children(func() {
			ui.Text(locales.TourStepCount(step+1, len(tourSteps))).Style(tourStepLabelStyle)
			ui.Text(def.title()).Style(tourTitleStyle)
			ui.Text(def.desc()).Style(tourDescStyle)
			ui.Row().Style(tourDotsStyle).Children(func() {
				for i := range tourSteps {
					w := float32(6)
					color := s.Palette.Border
					if i == step {
						w = 18
						color = s.Palette.Danger
					}
					ui.Box().Style(s.Width(w), s.Height(6), s.Radius(3), s.Background(color))
				}
			})
			ui.Row().Style(tourActionsStyle).Children(func() {
				if !last {
					ui.Button(locales.TourSkip()).Style(tourSkipStyle).OnClick(a.skipTour)
				}
				ui.PrimaryButton(nextLabel).Style(tourNextStyle).OnClick(a.nextTour)
			})
		})
}

// tourNub draws the small pointer that joins the card to the target.
func tourNub(p *ui.Painter, r ui.Rect, nubX float32, below bool) {
	nx := nubX
	if nx < r.X+tourNubMinInset || nx > r.X+r.W-tourNubMinInset {
		return
	}
	baseY := r.Y
	tipY := r.Y - tourNubSize
	if !below {
		baseY = r.Y + r.H
		tipY = r.Y + r.H + tourNubSize
	}
	tri := new(ui.Path).
		MoveTo(nx-tourNubSize, baseY).
		LineTo(nx, tipY).
		LineTo(nx+tourNubSize, baseY).
		Close()
	p.FillPath(tri, s.Palette.Surface)
	edge := new(ui.Path).
		MoveTo(nx-tourNubSize, baseY).
		LineTo(nx, tipY).
		LineTo(nx+tourNubSize, baseY)
	p.StrokePath(edge, 1, s.Palette.Border)
}

// placeTourCard chooses the card position below the target when it fits,
// else above it, clamped inside the window. nubX is where the pointer
// meets the target's center, kept away from the card's rounded corners.
func placeTourCard(hole ui.Rect, winW, winH float32) (x, y, nubX float32, below bool) {
	x = hole.X + hole.W/2 - tourCardWidth/2
	maxX := winW - tourCardMargin - tourCardWidth
	if x > maxX {
		x = maxX
	}
	if x < tourCardMargin {
		x = tourCardMargin
	}
	below = hole.Y+hole.H+tourCardGap+tourCardHeight <= winH-tourCardMargin
	if below {
		y = hole.Y + hole.H + tourCardGap
	} else {
		y = hole.Y - tourCardGap - tourCardHeight
		if y < tourCardMargin {
			y = tourCardMargin
		}
	}
	nubX = hole.X + hole.W/2
	if nubX < x+tourNubMinInset {
		nubX = x + tourNubMinInset
	}
	if nubX > x+tourCardWidth-tourNubMinInset {
		nubX = x + tourCardWidth - tourNubMinInset
	}
	return x, y, nubX, below
}

func tourCutoutRadius(hole ui.Rect) float32 {
	return min(hole.H/2, 24)
}

func tourRoundRect(path *ui.Path, r ui.Rect, radius float32) *ui.Path {
	radius = max(0, min(radius, min(r.W, r.H)/2))
	const k = 0.5522847498
	path.MoveTo(r.X+radius, r.Y)
	path.LineTo(r.X+r.W-radius, r.Y)
	path.CubeTo(r.X+r.W-radius+radius*k, r.Y, r.X+r.W, r.Y+radius-radius*k, r.X+r.W, r.Y+radius)
	path.LineTo(r.X+r.W, r.Y+r.H-radius)
	path.CubeTo(r.X+r.W, r.Y+r.H-radius+radius*k, r.X+r.W-radius+radius*k, r.Y+r.H, r.X+r.W-radius, r.Y+r.H)
	path.LineTo(r.X+radius, r.Y+r.H)
	path.CubeTo(r.X+radius-radius*k, r.Y+r.H, r.X, r.Y+r.H-radius+radius*k, r.X, r.Y+r.H-radius)
	path.LineTo(r.X, r.Y+radius)
	path.CubeTo(r.X, r.Y+radius-radius*k, r.X+radius-radius*k, r.Y, r.X+radius, r.Y)
	return path.Close()
}

// tourScrimPath is the full-window path with the target cut out.
func tourScrimPath(window, hole ui.Rect, radius float32) *ui.Path {
	p := new(ui.Path).
		MoveTo(window.X, window.Y).
		LineTo(window.X+window.W, window.Y).
		LineTo(window.X+window.W, window.Y+window.H).
		LineTo(window.X, window.Y+window.H).
		Close()
	tourRoundRect(p, hole, radius)
	return p.FillRule(ui.EvenOdd)
}

func (a *Desktop) tourAnchor(step int) ui.Element {
	if step < 0 || step >= len(tourSteps) {
		return ui.Element{}
	}
	return tourSteps[step].anchor(a)
}

// syncTourHole follows the current target after each frame, so the cutout
// stays on the control when the window resizes or the step changes.
func (a *Desktop) syncTourHole() {
	if !a.tourOpen.Peek() {
		if !a.tourHole.Peek().Empty() {
			a.tourHole.Set(ui.Rect{})
		}
		return
	}
	a.updateTourHole()
}

func (a *Desktop) updateTourHole() {
	step := a.tourStep.Peek()
	if step < 0 || step >= len(tourSteps) {
		return
	}
	r := a.tourAnchor(step).Bounds()
	if r.Empty() {
		return
	}
	hole := ui.Rect{
		X: r.X - tourCutoutPad,
		Y: r.Y - tourCutoutPad,
		W: r.W + tourCutoutPad*2,
		H: r.H + tourCutoutPad*2,
	}
	if hole != a.tourHole.Peek() {
		a.tourHole.Set(hole)
	}
}

func (a *Desktop) nextTour() {
	if !a.tourOpen.Peek() {
		return
	}
	next := a.tourStep.Peek() + 1
	if next >= len(tourSteps) {
		a.finishTour()
		return
	}
	a.tourStep.Set(next)
	a.updateTourHole()
}

func (a *Desktop) prevTour() {
	if !a.tourOpen.Peek() {
		return
	}
	prev := a.tourStep.Peek() - 1
	if prev < 0 {
		return
	}
	a.tourStep.Set(prev)
	a.updateTourHole()
}

func (a *Desktop) skipTour() { a.finishTour() }

func (a *Desktop) finishTour() {
	if !a.tourOpen.Peek() {
		return
	}
	a.tourOpen.Set(false)
	a.tourHole.Set(ui.Rect{})
	cur := a.mgr.Settings()
	if cur.TourSeen {
		return
	}
	cur.TourSeen = true
	if err := a.mgr.ApplySettings(cur); err != nil {
		log.Printf("save tour state: %v", err)
		a.toast(toastError, locales.ErrorSaveTourProgress(errorText(err)))
	}
}
