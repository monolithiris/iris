// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"image"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

func (u *launcherUI) titleBar(gtx layout.Context) layout.Dimensions {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(36))
	gtx.Constraints = layout.Exact(size)
	paint.FillShape(gtx.Ops, launcherColor(0x0e0f11), clip.Rect(image.Rectangle{Max: size}).Op())
	paint.FillShape(gtx.Ops, launcherColor(0x28292d), clip.Rect(image.Rect(0, size.Y-1, size.X, size.Y)).Op())
	maxLabel, maxAction := "Maximize", system.ActionMaximize
	if u.windowMode == app.Maximized {
		maxLabel, maxAction = "Restore window", system.ActionUnmaximize
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			bounds := gtx.Constraints.Max
			drag := clip.Rect(image.Rectangle{Max: bounds}).Push(gtx.Ops)
			system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
			drag.Pop()
			iconSize := gtx.Dp(18)
			iconX := gtx.Dp(10)
			iconY := (bounds.Y - iconSize) / 2
			iconOff := op.Offset(image.Pt(iconX, iconY)).Push(gtx.Ops)
			openWatchMarkWidget(18)(gtx)
			iconOff.Pop()
			labelX := iconX + iconSize + gtx.Dp(8)

			// Measure the label at its natural height before centering it.
			// A stretched label aligns its text to the top of its own box.
			labelContext := gtx
			labelContext.Constraints = layout.Constraints{Max: image.Pt(max(0, bounds.X-labelX), bounds.Y)}
			record := op.Record(gtx.Ops)
			label := u.label(12, "OpenWatch", launcherInk)(labelContext)
			call := record.Stop()
			offset := op.Offset(image.Pt(labelX, (bounds.Y-label.Size.Y)/2)).Push(gtx.Ops)
			call.Add(gtx.Ops)
			offset.Pop()
			return layout.Dimensions{Size: bounds}
		}),
		layout.Rigid(u.windowButton(&u.minimizeWindow, "Minimize", system.ActionMinimize)),
		layout.Rigid(u.windowButton(&u.maximizeWindow, maxLabel, maxAction)),
		layout.Rigid(u.windowButton(&u.closeWindow, "Close", system.ActionClose)))
}

func (u *launcherUI) sidebar(gtx layout.Context) layout.Dimensions {
	size := image.Pt(gtx.Dp(176), gtx.Constraints.Max.Y)
	gtx.Constraints = layout.Exact(size)
	paint.FillShape(gtx.Ops, launcherColor(launcherControl), clip.Rect(image.Rectangle{Max: size}).Op())
	paint.FillShape(gtx.Ops, launcherColor(launcherLine), clip.Rect(image.Rect(size.X-1, 0, size.X, size.Y)).Op())
	brand := func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 2, Right: 2, Top: 4, Bottom: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			title := material.Label(u.theme, 15, "OpenWatch")
			title.Color = launcherColor(launcherInk)
			title.Font.Weight = font.SemiBold
			title.MaxLines = 1
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(openWatchMarkWidget(26)),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Flexed(1, title.Layout))
		})
	}
	var footerBtn layout.Widget
	if u.session != nil {
		footerBtn = u.sideButton(&u.signOut, "Sign out", false, u.signOutOfServer)
	} else if u.server != "" {
		footerBtn = u.sideButton(&u.openSignIn, "Sign in", false, func() { u.openAuthModalFrom(false, &u.openSignIn) })
	}
	return layout.Inset{Top: 16, Bottom: 14, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(brand),
			layout.Rigid(u.sideTab(&u.connectionTab, "Play", "Connection")),
			layout.Rigid(layout.Spacer{Height: 4}.Layout),
			layout.Rigid(u.sideTab(&u.settingsTab, "Settings", "Settings")),
			layout.Rigid(layout.Spacer{Height: 4}.Layout),
			layout.Rigid(u.sideTab(&u.aboutTab, "About", "About")),
			layout.Flexed(1, layout.Spacer{}.Layout),
		}
		if footerBtn != nil {
			children = append(children, layout.Rigid(footerBtn))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (u *launcherUI) sideTab(c *widget.Clickable, label, page string) layout.Widget {
	return u.sideButton(c, label, u.page == page, func() { u.openPage(page) })
}

func (u *launcherUI) sideButton(c *widget.Clickable, label string, selected bool, action func()) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if u.busy {
			gtx = gtx.Disabled()
		} else if c.Clicked(gtx) {
			action()
			gtx.Execute(op.InvalidateCmd{})
		}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.SelectedOp(selected).Add(gtx.Ops)
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			bg, ink := uint32(launcherControl), uint32(launcherMuted)
			if selected || c.Hovered() || gtx.Focused(c) {
				bg, ink = launcherHover, launcherInk
			}
			content := launcherInset(layout.Inset{Left: 12, Right: 8, Top: 10, Bottom: 10}, u.label(14, label, ink))
			var dims layout.Dimensions
			if gtx.Focused(c) {
				border := widget.Border{Color: launcherColor(launcherInk), Width: 1, CornerRadius: 8}
				dims = border.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return launcherCard(gtx, 0, bg, content)
				})
			} else {
				dims = launcherCard(gtx, 0, bg, content)
			}
			if selected {
				y := (dims.Size.Y - gtx.Dp(18)) / 2
				paint.FillShape(gtx.Ops, launcherColor(launcherAccent), clip.Rect(image.Rect(gtx.Dp(3), y, gtx.Dp(6), y+gtx.Dp(18))).Op())
			}
			return dims
		})
	}
}

func (u *launcherUI) windowButton(c *widget.Clickable, title string, action system.Action) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if c.Clicked(gtx) {
			u.w.Perform(action)
		}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			size := image.Pt(gtx.Dp(44), gtx.Constraints.Max.Y)
			semantic.Button.Add(gtx.Ops)
			semantic.LabelOp(title).Add(gtx.Ops)
			if c.Hovered() || gtx.Focused(c) {
				hex := uint32(0x28292d)
				if action == system.ActionClose {
					hex = 0x9e322c
				}
				paint.FillShape(gtx.Ops, launcherColor(hex), clip.Rect(image.Rectangle{Max: size}).Op())
			}
			off := op.Offset(image.Pt((size.X-gtx.Dp(12))/2, (size.Y-gtx.Dp(12))/2)).Push(gtx.Ops)
			windowGlyph(gtx, action)
			off.Pop()
			return layout.Dimensions{Size: size}
		})
	}
}

func windowGlyph(gtx layout.Context, action system.Action) {
	px := float32(gtx.Dp(12)) / 12
	var path clip.Path
	path.Begin(gtx.Ops)
	point := func(x, y float32) f32.Point { return f32.Pt(px*x, px*y) }
	line := func(x1, y1, x2, y2 float32) { path.MoveTo(point(x1, y1)); path.LineTo(point(x2, y2)) }
	switch action {
	case system.ActionMinimize:
		line(1, 6, 11, 6)
	case system.ActionMaximize:
		path.MoveTo(point(1, 1))
		path.LineTo(point(11, 1))
		path.LineTo(point(11, 11))
		path.LineTo(point(1, 11))
		path.Close()
	case system.ActionUnmaximize:
		path.MoveTo(point(1, 4))
		path.LineTo(point(8, 4))
		path.LineTo(point(8, 11))
		path.LineTo(point(1, 11))
		path.Close()
		path.MoveTo(point(4, 4))
		path.LineTo(point(4, 1))
		path.LineTo(point(11, 1))
		path.LineTo(point(11, 8))
		path.LineTo(point(8, 8))
	case system.ActionClose:
		line(1, 1, 11, 11)
		line(11, 1, 1, 11)
	}
	paint.FillShape(gtx.Ops, launcherColor(launcherInk), clip.Stroke{Path: path.End(), Width: max(1, px)}.Op())
}
