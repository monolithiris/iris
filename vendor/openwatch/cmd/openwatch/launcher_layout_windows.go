// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"strings"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"openwatch/data"
	"openwatch/internal/version"
)

const (
	launcherSurface    = 0x141518
	launcherPanel      = 0x202124
	launcherCardBorder = 0x2d2e32
	launcherInk        = 0xf7f7f5
	launcherMuted      = 0xb0b0af
	launcherAccent     = 0xffad18
	launcherLine       = 0x38393d
	launcherControl    = 0x1a1b1e
	launcherHover      = 0x303136
	launcherErrorInk   = 0xf28b82
	launcherSuccessInk = 0x9aca9e

	launcherLegalNotice = "OpenWatch - Copyright (C) 2026 OpenWatch Team. Licensed under the OpenWatch Snapshot License, Version 1.0 (LicenseRef-OpenWatch-Snapshot-1.0, source-available non-commercial), provided AS IS, WITHOUT WARRANTY OF ANY KIND. Independent community interoperability server and launcher; not affiliated with, endorsed by, or sponsored by Blizzard Entertainment, Inc. All third-party trademarks belong to their respective owners. Requires your own lawfully obtained local game installation."
)

func (u *launcherUI) draw(gtx layout.Context) {
	u.wide = gtx.Constraints.Max.X >= gtx.Dp(840)
	rosterVisible := !u.consentOpen && !u.authModalOpen && !u.noIntegrityOpen && u.page == "Connection"
	if u.rosterVisible != rosterVisible {
		u.rosterVisible = rosterVisible
		u.confirmRemove = ""
		u.stopUnsavedServerProbes()
		u.list.Position = layout.Position{}
	}
	u.serverKeys(gtx)
	if rv := !u.consentOpen && !u.authModalOpen && !u.noIntegrityOpen && u.page == "Connection"; u.rosterVisible != rv {
		u.rosterVisible = rv
	}
	if u.pendingFocus != nil {
		gtx.Execute(key.FocusCmd{Tag: u.pendingFocus})
		u.pendingFocus = nil
	}
	paint.Fill(gtx.Ops, launcherColor(launcherSurface))
	layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Rigid(u.titleBar), layout.Flexed(1, u.drawBody))
}

func (u *launcherUI) openAuthModal(register bool) {
	u.openAuthModalFrom(register, &u.play)
}

func (u *launcherUI) openAuthModalFrom(register bool, returnFocus event.Tag) {
	if u.busy || u.server == "" {
		return
	}
	u.dismissServerControls()
	u.authModalOpen = true
	u.authReturnFocus = returnFocus
	u.authError, u.authNotice = "", ""
	u.report, u.reportCopied = "", false
	u.authList.Position = layout.Position{}
	u.registering = register
	u.manualLogin = false
	u.password.SetText("")
	u.confirm.SetText("")
	u.invite.SetText("")
	switch {
	case !register && u.canContinueSaved():
		u.pendingFocus = &u.signInButton
	case !register && strings.TrimSpace(u.account.Text()) != "":
		u.pendingFocus = &u.password
	default:
		u.pendingFocus = &u.account
	}
}

func (u *launcherUI) closeAuth() {
	if u.busy {
		return
	}
	u.authModalOpen = false
	u.registering = false
	u.manualLogin = false
	u.authError, u.authNotice = "", ""
	u.password.SetText("")
	u.confirm.SetText("")
	u.invite.SetText("")
	if u.authReturnFocus != nil {
		u.pendingFocus = u.authReturnFocus
		u.authReturnFocus = nil
	} else {
		u.pendingFocus = &u.play
	}
}

func (u *launcherUI) drawBody(gtx layout.Context) layout.Dimensions {
	if u.consentOpen && u.session != nil && u.session.Welcome.Integrity != nil {
		return u.drawIntegrityConsent(gtx)
	}
	size := gtx.Constraints.Max
	baseCtx := gtx
	baseCtx.Constraints = layout.Exact(size)
	if (u.authModalOpen && u.session == nil) || (u.noIntegrityOpen && u.session != nil) {
		baseCtx = baseCtx.Disabled()
	}
	if u.wide {
		layout.Flex{}.Layout(baseCtx, layout.Rigid(u.sidebar), layout.Flexed(1, u.drawDashboard))
	} else {
		layout.Flex{Axis: layout.Vertical}.Layout(baseCtx, layout.Rigid(u.header), layout.Flexed(1, u.drawDashboard))
	}
	if u.authModalOpen && u.session == nil {
		u.drawAuthModal(gtx)
	} else if u.noIntegrityOpen && u.session != nil {
		u.drawNoIntegrityModal(gtx)
	}
	return layout.Dimensions{Size: size}
}

func (u *launcherUI) drawNoIntegrityModal(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	if !u.busy {
		if _, ok := gtx.Event(pointer.Filter{Target: &u.noIntegrityDismiss, Kinds: pointer.Press}); ok {
			u.closeNoIntegrityWarning()
			gtx.Execute(op.InvalidateCmd{})
			return layout.Dimensions{Size: size}
		}
	}
	paint.FillShape(gtx.Ops, color.NRGBA{A: 156}, clip.Rect(image.Rectangle{Max: size}).Op())
	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	event.Op(gtx.Ops, &u.noIntegrityDismiss)
	area.Pop()

	short := size.Y < gtx.Dp(580)
	outerInset := unit.Dp(24)
	cardPad := unit.Dp(22)
	if short {
		outerInset = 14
		cardPad = 18
	}

	return layout.Inset{Top: outerInset, Bottom: outerInset, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(430))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			for {
				if _, ok := gtx.Event(pointer.Filter{Target: &u.noIntegritySink, Kinds: pointer.Press}); !ok {
					break
				}
			}
			return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Constraints.Min
				sink := clip.Rect(image.Rectangle{Max: sz}).Push(gtx.Ops)
				event.Op(gtx.Ops, &u.noIntegritySink)
				sink.Pop()
				return layout.Dimensions{Size: sz}
			}, func(gtx layout.Context) layout.Dimensions {
				return launcherBorderedCard(gtx, cardPad, launcherPanel, launcherAccent, false, func(gtx layout.Context) layout.Dimensions {
					return u.drawNoIntegrityModalContent(gtx, short)
				})
			})
		})
	})
}

func (u *launcherUI) drawNoIntegrityModalContent(gtx layout.Context, short bool) layout.Dimensions {
	subtitle := u.identity.Server
	if subtitle == "" {
		subtitle = u.server
	}
	if s := u.findServer(subtitle); s != nil && s.label != "" {
		subtitle = s.label + " (" + subtitle + ")"
	}
	headerWidget := func(gtx layout.Context) layout.Dimensions {
		if short {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(openWatchMarkWidget(22)),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Rigid(u.headline(19, "No Server Integrity Checks")),
					)
				}),
				layout.Rigid(layout.Spacer{Height: 3}.Layout),
				layout.Rigid(u.centeredLabel(12, subtitle, launcherMuted)),
			)
		}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(openWatchMarkWidget(30)),
			layout.Rigid(layout.Spacer{Height: 6}.Layout),
			layout.Rigid(u.headline(21, "No Server Integrity Checks")),
			layout.Rigid(layout.Spacer{Height: 3}.Layout),
			layout.Rigid(u.centeredLabel(13, subtitle, launcherMuted)),
		)
	}

	bodyRows := []layout.Widget{
		u.label(13, "This server does not have integrity checks turned on. Understand the risks before joining:", launcherInk),
		u.label(13, "• Other players on this server are not checked for cheats or modified game clients.", launcherMuted),
		u.label(13, "• Match fairness cannot be verified while integrity checks are disabled.", launcherMuted),
		u.label(13, "• The official OpenWatch Launcher still filters untrusted server traffic locally to protect your PC.", launcherMuted),
	}
	footerWidget := u.actionPair(
		u.secondary(&u.noIntegrityCancel, "Cancel", true, u.closeNoIntegrityWarning),
		u.button(&u.noIntegrityLaunch, "Launch anyway", true, u.acceptNoIntegrityWarning),
	)

	innerW := gtx.Constraints.Max.X
	innerMaxH := gtx.Constraints.Max.Y
	measureCtx := gtx
	measureCtx.Constraints = layout.Constraints{Min: image.Pt(innerW, 0), Max: image.Pt(innerW, innerMaxH)}

	hdrRec := op.Record(gtx.Ops)
	hdrDims := headerWidget(measureCtx)
	hdrCall := hdrRec.Stop()

	ftrRec := op.Record(gtx.Ops)
	ftrDims := footerWidget(measureCtx)
	ftrCall := ftrRec.Stop()

	topGap := gtx.Dp(12)
	botGap := gtx.Dp(14)
	bodyMaxH := max(0, innerMaxH-hdrDims.Size.Y-ftrDims.Size.Y-topGap-botGap)

	bodyCtx := gtx
	bodyCtx.Constraints = layout.Constraints{Min: image.Pt(innerW, 0), Max: image.Pt(innerW, bodyMaxH)}
	bodyRec := op.Record(gtx.Ops)
	list := material.List(u.theme, &u.noIntegrityList)
	bodyDims := list.Layout(bodyCtx, len(bodyRows), func(gtx layout.Context, i int) layout.Dimensions {
		if i+1 == len(bodyRows) {
			return bodyRows[i](gtx)
		}
		return layout.Inset{Bottom: 8}.Layout(gtx, bodyRows[i])
	})
	bodyCall := bodyRec.Stop()

	y := 0
	hdrCall.Add(gtx.Ops)
	y += hdrDims.Size.Y + topGap
	off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	bodyCall.Add(gtx.Ops)
	off.Pop()
	y += bodyDims.Size.Y + botGap
	off = op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	ftrCall.Add(gtx.Ops)
	off.Pop()
	y += ftrDims.Size.Y

	return layout.Dimensions{Size: image.Pt(innerW, min(y, innerMaxH))}
}

func (u *launcherUI) drawAuthModal(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	if !u.busy {
		if _, ok := gtx.Event(pointer.Filter{Target: &u.authDismiss, Kinds: pointer.Press}); ok {
			u.closeAuth()
			gtx.Execute(op.InvalidateCmd{})
			return layout.Dimensions{Size: size}
		}
	}
	paint.FillShape(gtx.Ops, color.NRGBA{A: 156}, clip.Rect(image.Rectangle{Max: size}).Op())
	area := clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops)
	event.Op(gtx.Ops, &u.authDismiss)
	area.Pop()

	short := size.Y < gtx.Dp(580)
	outerInset := unit.Dp(24)
	cardPad := unit.Dp(22)
	if short {
		outerInset = 14
		cardPad = 18
	}

	return layout.Inset{Top: outerInset, Bottom: outerInset, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(384))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			for {
				if _, ok := gtx.Event(pointer.Filter{Target: &u.authModalSink, Kinds: pointer.Press}); !ok {
					break
				}
			}
			return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Constraints.Min
				sink := clip.Rect(image.Rectangle{Max: sz}).Push(gtx.Ops)
				event.Op(gtx.Ops, &u.authModalSink)
				sink.Pop()
				return layout.Dimensions{Size: sz}
			}, func(gtx layout.Context) layout.Dimensions {
				return launcherBorderedCard(gtx, cardPad, launcherPanel, launcherLine, false, func(gtx layout.Context) layout.Dimensions {
					return u.drawAuthModalContent(gtx, short)
				})
			})
		})
	})
}

func (u *launcherUI) drawAuthModalContent(gtx layout.Context, short bool) layout.Dimensions {
	headerWidget := u.authHeaderWidget(short)
	bodyRows, footerRows := u.authBodyAndFooterRows()
	footerWidget := func(gtx layout.Context) layout.Dimensions {
		return launcherStack(gtx, footerRows...)
	}

	innerW := gtx.Constraints.Max.X
	innerMaxH := gtx.Constraints.Max.Y
	measureCtx := gtx
	measureCtx.Constraints = layout.Constraints{Min: image.Pt(innerW, 0), Max: image.Pt(innerW, innerMaxH)}

	hdrRec := op.Record(gtx.Ops)
	hdrDims := headerWidget(measureCtx)
	hdrCall := hdrRec.Stop()

	ftrRec := op.Record(gtx.Ops)
	ftrDims := footerWidget(measureCtx)
	ftrCall := ftrRec.Stop()

	topGap := gtx.Dp(10)
	botGap := gtx.Dp(10)
	if len(bodyRows) == 0 {
		topGap = 0
	}
	bodyMaxH := max(0, innerMaxH-hdrDims.Size.Y-ftrDims.Size.Y-topGap-botGap)

	var bodyDims layout.Dimensions
	var bodyCall op.CallOp
	if len(bodyRows) > 0 {
		bodyCtx := gtx
		bodyCtx.Constraints = layout.Constraints{Min: image.Pt(innerW, 0), Max: image.Pt(innerW, bodyMaxH)}
		bodyRec := op.Record(gtx.Ops)
		list := material.List(u.theme, &u.authList)
		bodyDims = list.Layout(bodyCtx, len(bodyRows), func(gtx layout.Context, i int) layout.Dimensions {
			if i+1 == len(bodyRows) {
				return bodyRows[i](gtx)
			}
			return layout.Inset{Bottom: 8}.Layout(gtx, bodyRows[i])
		})
		bodyCall = bodyRec.Stop()
	}

	y := 0
	hdrCall.Add(gtx.Ops)
	y += hdrDims.Size.Y
	if len(bodyRows) > 0 {
		y += topGap
		off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		bodyCall.Add(gtx.Ops)
		off.Pop()
		y += bodyDims.Size.Y
	}
	y += botGap
	off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	ftrCall.Add(gtx.Ops)
	off.Pop()
	y += ftrDims.Size.Y

	return layout.Dimensions{Size: image.Pt(innerW, min(y, innerMaxH))}
}

func (u *launcherUI) authHeaderWidget(short bool) layout.Widget {
	title := "Sign in"
	if u.registering {
		title = "Create account"
	}
	subtitle := "OpenWatch"
	if s := u.findServer(u.server); s != nil {
		subtitle = serverDisplayName(s)
	} else if u.server != "" {
		subtitle = u.server
	}
	if short {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(openWatchMarkWidget(22)),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Rigid(u.headline(20, title)),
					)
				}),
				layout.Rigid(layout.Spacer{Height: 2}.Layout),
				layout.Rigid(u.centeredLabel(12, subtitle, launcherMuted)),
			)
		}
	}
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(openWatchMarkWidget(32)),
			layout.Rigid(layout.Spacer{Height: 6}.Layout),
			layout.Rigid(u.centeredLabel(13, subtitle, launcherMuted)),
			layout.Rigid(layout.Spacer{Height: 2}.Layout),
			layout.Rigid(u.headline(22, title)),
		)
	}
}

func (u *launcherUI) authQuietPair(first, second layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, first),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Flexed(1, second),
		)
	}
}

func (u *launcherUI) authBodyAndFooterRows() (body []layout.Widget, footer []layout.Widget) {
	if u.server == "" {
		body = []layout.Widget{u.centeredLabel(14, "Select a server", launcherMuted)}
		footer = []layout.Widget{u.quietAction(&u.closeAuthModal, "Cancel", u.closeAuth)}
		return body, footer
	}

	if u.authError != "" {
		footer = append(footer, u.centeredLabel(13, u.authError, launcherErrorInk))
	} else if u.authNotice != "" {
		footer = append(footer, u.centeredLabel(13, u.authNotice, launcherSuccessInk))
	}
	if u.report != "" {
		footer = append(footer, u.reportButton())
	}

	if !u.registering && !u.manualLogin && u.canContinueSaved() {
		body = []layout.Widget{
			u.centeredLabel(14, "Saved login for "+u.saved[u.server].Account, launcherMuted),
		}
		footer = append(footer,
			u.button(&u.signInButton, u.busyActionLabel("Continue"), true, func() { u.authenticate(launcherContinue) }),
			u.authQuietPair(
				u.quietAction(&u.back, "Use password", func() {
					u.manualLogin = true
					u.authError, u.authNotice = "", ""
					u.authList.Position = layout.Position{}
					u.pendingFocus = &u.password
				}),
				u.quietAction(&u.closeAuthModal, "Cancel", u.closeAuth),
			),
			u.quietAction(&u.forget, "Forget saved login", func() {
				if err := forgetRememberedLogin(u.base, u.server); err != nil {
					u.failAuth(err.Error())
					return
				}
				delete(u.saved, u.server)
				u.remember.Value = false
				u.authNotice, u.authError = "Saved login removed.", ""
				if strings.TrimSpace(u.account.Text()) != "" {
					u.pendingFocus = &u.password
				} else {
					u.pendingFocus = &u.account
				}
			}),
		)
		return body, footer
	}

	body = append(body, u.input(&u.account, "Account", ""), u.input(&u.password, "Password", ""))
	if u.registering {
		body = append(body, u.input(&u.confirm, "Confirm password", ""), u.input(&u.invite, "Invite code", ""))
		footer = append(footer,
			u.button(&u.register, u.busyActionLabel("Create account"), true, func() { u.authenticate(launcherRegister) }),
			u.authQuietPair(
				u.quietAction(&u.back, "Back to sign in", func() {
					u.registering = false
					u.authError, u.authNotice = "", ""
					u.authList.Position = layout.Position{}
					u.confirm.SetText("")
					u.invite.SetText("")
					if strings.TrimSpace(u.account.Text()) != "" {
						u.pendingFocus = &u.password
					} else {
						u.pendingFocus = &u.account
					}
				}),
				u.quietAction(&u.closeAuthModal, "Cancel", u.closeAuth),
			),
		)
		return body, footer
	}

	body = append(body, func(gtx layout.Context) layout.Dimensions {
		if u.busy {
			gtx = gtx.Disabled()
		}
		check := material.CheckBox(u.theme, &u.remember, "Remember me")
		check.Color = launcherColor(launcherInk)
		check.IconColor = launcherColor(launcherAccent)
		return check.Layout(gtx)
	})
	footer = append(footer,
		u.button(&u.signInButton, u.busyActionLabel("Sign in"), true, func() { u.authenticate(launcherSignIn) }),
		u.authQuietPair(
			u.quietAction(&u.register, "Create account", func() {
				u.registering = true
				u.authError, u.authNotice = "", ""
				u.authList.Position = layout.Position{}
				u.pendingFocus = &u.account
			}),
			u.quietAction(&u.closeAuthModal, "Cancel", u.closeAuth),
		),
	)
	if u.canContinueSaved() {
		footer = append(footer, u.quietAction(&u.forget, "Use saved account", func() {
			u.manualLogin = false
			u.authError, u.authNotice = "", ""
			u.password.SetText("")
			u.pendingFocus = &u.signInButton
		}))
	}
	return body, footer
}

func (u *launcherUI) drawDashboard(gtx layout.Context) layout.Dimensions {
	if u.page == "Connection" && u.wide {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Flexed(1, u.drawPlayStage), layout.Rigid(u.footer))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Flexed(1, u.drawDashboardRows), layout.Rigid(u.footer))
}

// drawPlayStage renders the Evolution C Balanced Split Stage: full-width Server Spotlight hero card on top,
// with Servers (60%) and Activity (40%) side by side below. When the viewport height is too short for the
// hero plus a comfortable lower split, it gracefully scrolls vertically so no panel collapses.
func (u *launcherUI) drawPlayStage(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Top: 20, Bottom: 14, Left: 22, Right: 22}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.N.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(960))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			maxW, maxH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
			gap := gtx.Dp(14)

			heroCtx := gtx
			heroCtx.Constraints = layout.Constraints{Min: image.Pt(maxW, 0), Max: image.Pt(maxW, maxH)}
			heroRec := op.Record(gtx.Ops)
			heroDims := u.playPanel(heroCtx)
			heroCall := heroRec.Stop()

			availLower := maxH - heroDims.Size.Y - gap
			u.playSplitFits = availLower >= gtx.Dp(210)
			if u.playSplitFits {
				heroCall.Add(gtx.Ops)
				lowerY := heroDims.Size.Y + gap
				off := op.Offset(image.Pt(0, lowerY)).Push(gtx.Ops)
				lowerCtx := gtx
				lowerCtx.Constraints = layout.Exact(image.Pt(maxW, max(0, maxH-lowerY)))
				layout.Flex{}.Layout(lowerCtx,
					layout.Flexed(0.60, u.serverRosterCard),
					layout.Rigid(layout.Spacer{Width: 14}.Layout),
					layout.Flexed(0.40, u.activityCard),
				)
				off.Pop()
				return layout.Dimensions{Size: image.Pt(maxW, maxH)}
			}

			list := material.List(u.theme, &u.playScrollList)
			list.AnchorStrategy = material.Overlay
			return list.Layout(gtx, 2, func(gtx layout.Context, i int) layout.Dimensions {
				if i == 0 {
					return layout.Inset{Bottom: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						heroCall.Add(gtx.Ops)
						return heroDims
					})
				}
				return layout.Flex{}.Layout(gtx,
					layout.Flexed(0.60, u.serverRosterCard),
					layout.Rigid(layout.Spacer{Width: 14}.Layout),
					layout.Flexed(0.40, u.activityCard),
				)
			})
		})
	})
}

func (u *launcherUI) drawDashboardRows(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Top: 20, Bottom: 16, Left: 22, Right: 22}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.N.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(780))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return u.scrollRows(gtx, u.dashboardRows())
		})
	})
}

func (u *launcherUI) licenseRows() []layout.Widget {
	var rows []layout.Widget
	for _, section := range strings.Split(strings.ReplaceAll(data.LauncherLicense, "\r\n", "\n"), "\n\n") {
		if text := strings.TrimSpace(section); text != "" {
			rows = append(rows, u.label(13, text, launcherMuted))
		}
	}
	return rows
}

func (u *launcherUI) header(gtx layout.Context) layout.Dimensions {
	return launcherCard(gtx, 12, 0x1a1b1e, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Rigid(openWatchMarkWidget(22)), layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(u.tab(&u.connectionTab, "Play", "Connection")), layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(u.tab(&u.settingsTab, "Settings", "Settings")), layout.Rigid(layout.Spacer{Width: 6}.Layout),
			layout.Rigid(u.tab(&u.aboutTab, "About", "About")), layout.Flexed(1, layout.Spacer{}.Layout),
		}
		if u.session != nil {
			children = append(children, layout.Rigid(u.secondary(&u.signOut, "Sign out", true, u.signOutOfServer)))
		} else if u.server != "" {
			children = append(children, layout.Rigid(u.secondary(&u.openSignIn, "Sign in", true, func() { u.openAuthModalFrom(false, &u.openSignIn) })))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

func (u *launcherUI) openPage(page string) {
	u.page = page
	u.list.Position = layout.Position{}
	u.playScrollList.Position = layout.Position{}
	u.addingServer = false
	u.editingServer = nil
	u.confirmRemove = ""
	u.authModalOpen = false
	u.authError, u.authNotice = "", ""
	u.noIntegrityOpen = false
	u.consentOpen, u.consentLaunch, u.consentError = false, false, ""
	u.stopUnsavedServerProbes()
	if page == "Connection" {
		u.refreshServers(false)
	}
}

func (u *launcherUI) signOutOfServer() {
	u.signOutSession()
	u.dismissServerControls()
	u.refreshServers(false)
	u.status = "Signed out."
}

func (u *launcherUI) tab(c *widget.Clickable, label, page string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		selected := u.page == page
		if u.busy {
			gtx = gtx.Disabled()
		} else if c.Clicked(gtx) {
			u.openPage(page)
			gtx.Execute(op.InvalidateCmd{})
		}
		return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.SelectedOp(selected).Add(gtx.Ops)
			bg, ink := uint32(launcherControl), uint32(launcherMuted)
			if selected || c.Hovered() || gtx.Focused(c) {
				bg, ink = launcherHover, launcherInk
			}
			content := launcherInset(layout.Inset{Left: 14, Right: 14, Top: 9, Bottom: 9}, u.label(14, label, ink))
			borderHex := uint32(launcherLine)
			if gtx.Focused(c) {
				borderHex = launcherInk
			} else if selected {
				borderHex = launcherHover
			}
			border := widget.Border{Color: launcherColor(borderHex), Width: 1, CornerRadius: 8}
			dims := border.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return launcherCard(gtx, 0, bg, content)
			})
			if selected {
				insetX := min(gtx.Dp(10), dims.Size.X/4)
				barH := gtx.Dp(2)
				paint.FillShape(gtx.Ops, launcherColor(launcherAccent), clip.Rect(image.Rect(insetX, dims.Size.Y-barH-gtx.Dp(2), dims.Size.X-insetX, dims.Size.Y-gtx.Dp(2))).Op())
			}
			return dims
		})
	}
}

func (u *launcherUI) dashboardRows() []layout.Widget {
	var rows []layout.Widget
	switch u.page {
	case "About":
		aboutHead := []layout.Widget{
			u.headline(25, "OpenWatch"),
			u.label(13, "Launcher "+version.Full(), launcherMuted),
			u.panel(u.label(13, launcherLegalNotice, launcherInk)),
		}
		if u.session != nil {
			connRows := []layout.Widget{
				u.headline(15, "Connected server"),
				u.label(12, "Version: "+formatServerBuild(u.session.Welcome.ServerVersion, u.session.Welcome.ServerCommit, u.session.Welcome.ServerProtocol, true), launcherInk),
			}
			if src := formatServerSource(u.session.Welcome.Source); src != "" {
				connRows = append(connRows, u.label(12, "Source: "+src, launcherInk))
			}
			aboutHead = append(aboutHead, u.panel(connRows...))
		}
		rows = append(aboutHead, u.licenseRows()...)
	case "Settings":
		save := func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(180))
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return u.button(&u.saveArgs, u.busyActionLabel("Save settings"), true, u.saveSettings)(gtx)
			})
		}
		rows = []layout.Widget{u.headline(28, "Settings"),
			u.panel(
				u.headline(18, "Game"),
				u.gameField(),
				u.input(&u.launchArgs, "Launch arguments", "Optional"),
				save,
			),
			u.integritySettingsCard(),
			u.diagnosticsSettingsCard(),
		}
	default:
		return u.playRows()
	}
	if u.activity != "" {
		rows = append(rows, u.activityCard)
	}
	return rows
}

func (u *launcherUI) serverVersionBadgeRow() layout.Widget {
	var ver, commit string
	var proto int
	var known bool
	if u.session != nil {
		ver = u.session.Welcome.ServerVersion
		commit = u.session.Welcome.ServerCommit
		proto = u.session.Welcome.ServerProtocol
		known = true
	} else if s := u.findServer(u.server); s != nil && s.statusFresh() && s.status.Online && s.status.VersionKnown {
		ver = s.status.ServerVersion
		commit = s.status.ServerCommit
		proto = s.status.ServerProtocol
		known = true
	}
	notice := classifyServerVersion(ver, commit, proto, known, version.Release, u.minServerVersion)
	if notice.State == serverVersionOK {
		return nil
	}
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := gtx.Dp(6)
				paint.FillShape(gtx.Ops, launcherColor(launcherAccent), clip.Ellipse(image.Rect(0, 0, size, size)).Op(gtx.Ops))
				return layout.Dimensions{Size: image.Pt(size, size)}
			}),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Flexed(1, u.label(13, notice.Summary, launcherAccent)))
	}
}

func (u *launcherUI) integrityBadgeRow() layout.Widget {
	if u.session == nil {
		return nil
	}
	if !u.session.Welcome.RequiresIntegrityConsent() {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					size := gtx.Dp(6)
					paint.FillShape(gtx.Ops, launcherColor(launcherAccent), clip.Ellipse(image.Rect(0, 0, size, size)).Op(gtx.Ops))
					return layout.Dimensions{Size: image.Pt(size, size)}
				}),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Flexed(1, u.label(13, "Server integrity checks are off on this server", launcherAccent)))
		}
	}
	disc := *u.session.Welcome.Integrity
	server := u.identity.Server
	if server == "" {
		server = u.server
	}
	consented := u.consents.hasConsent(server, disc.Digest)
	dot := uint32(launcherAccent)
	text := "Fair-play checks: review before play"
	if consented {
		dot = 0x9aca9e
		text = "Fair-play checks: enabled"
	}
	if hasElevatedIntegrityScope(disc.Scope) {
		text += " · elevated checks"
	}
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := gtx.Dp(6)
				paint.FillShape(gtx.Ops, launcherColor(dot), clip.Ellipse(image.Rect(0, 0, size, size)).Op(gtx.Ops))
				return layout.Dimensions{Size: image.Pt(size, size)}
			}),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Flexed(1, u.label(13, text, launcherMuted)))
	}
}

func (u *launcherUI) drawIntegrityConsent(gtx layout.Context) layout.Dimensions {
	disc := *u.session.Welcome.Integrity
	server := u.identity.Server
	if server == "" {
		server = u.server
	}
	items := describeIntegrityScope(disc.Scope)
	var standard, elevated []integrityScopeItem
	for _, it := range items {
		if it.Elevated {
			elevated = append(elevated, it)
		} else {
			standard = append(standard, it)
		}
	}

	overviewTitle := "Standard in-game checks only (no kernel anti-cheat)"
	overviewBody := "This server uses the same built-in anti-cheat checks that normal Overwatch already runs while you play. Unlike kernel-level anti-cheat, nothing is installed on your PC, nothing runs in the background after you close the game, and nothing outside your game folder or Overwatch itself is scanned."
	if len(elevated) > 0 {
		overviewTitle = "In-game checks plus optional PC-wide checks"
		overviewBody = "This server runs Overwatch's built-in in-game anti-cheat checks (no kernel driver, and nothing stays running after you close the game), plus extra PC-wide checks enabled by this server host (highlighted below)."
	}
	overviewRows := []layout.Widget{
		u.headline(16, overviewTitle),
		u.label(13, overviewBody, launcherInk),
		u.label(12, "No screen capture, no keylogging, and no blocking of streams or recordings. You can review or revoke this anytime in Settings.", launcherMuted),
	}
	if prev, ok := u.consents.get(server); ok && !strings.EqualFold(prev.Digest, disc.Digest) {
		overviewRows = append(overviewRows, u.label(13, "This server's anti-cheat policy changed since your previous consent. Review the updated checks below.", launcherAccent))
	}

	contentRows := []layout.Widget{
		u.headline(24, "Fair-Play & Anti-Cheat Checks"),
		u.label(13, "Server: "+server, launcherMuted),
		u.panel(overviewRows...),
	}
	if len(standard) > 0 {
		stdRows := []layout.Widget{u.headline(16, "What this server checks")}
		for _, it := range standard {
			stdRows = append(stdRows, u.label(13, "• "+it.Title, launcherInk), u.label(12, "  "+it.Description, launcherMuted))
		}
		contentRows = append(contentRows, u.panel(stdRows...))
	}
	if len(elevated) > 0 {
		elevRows := []layout.Widget{
			u.headline(16, "Heads up: Elevated PC-wide checks enabled"),
			u.label(12, "This server host turned on extra checks that look beyond the Overwatch process itself:", launcherAccent),
		}
		for _, it := range elevated {
			elevRows = append(elevRows, u.label(13, "• "+it.Title, launcherInk), u.label(12, "  "+it.Description, launcherMuted))
		}
		contentRows = append(contentRows, func(gtx layout.Context) layout.Dimensions {
			border := widget.Border{Color: launcherColor(launcherDanger), Width: 1, CornerRadius: 8}
			return border.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return launcherCard(gtx, 16, 0x291c1d, func(gtx layout.Context) layout.Dimensions {
					return launcherStack(gtx, elevRows...)
				})
			})
		})
	}

	detailsRows := []layout.Widget{
		u.headline(15, "How it works"),
		u.label(13, integrityModeDescription(disc.Mode), launcherInk),
	}
	var timing []string
	if disc.PollSeconds > 0 {
		timing = append(timing, fmt.Sprintf("Runs roughly every %d seconds while in-game", disc.PollSeconds))
	}
	if disc.RetentionDays > 0 {
		timing = append(timing, fmt.Sprintf("server logs auto-expire after %d days", disc.RetentionDays))
	}
	if len(timing) > 0 {
		detailsRows = append(detailsRows, u.label(12, strings.Join(timing, "; ")+".", launcherMuted))
	}
	policyLine := "Policy ID: " + shortDigest(disc.Digest)
	if disc.PolicyHash != "" {
		policyLine += " · Manifest: " + shortDigest(disc.PolicyHash)
	}
	detailsRows = append(detailsRows, u.label(12, policyLine, launcherMuted))
	contentRows = append(contentRows, u.panel(detailsRows...))

	var footerActions layout.Widget
	if u.consentLaunch {
		footerActions = u.actionPair(
			u.secondary(&u.consentDecline, "Cancel", true, u.declineIntegrityConsent),
			u.button(&u.consentAccept, "Agree & Play", true, u.acceptIntegrityConsent),
		)
	} else if !u.consents.hasConsent(server, disc.Digest) {
		footerActions = u.actionPair(
			u.secondary(&u.consentDecline, "Back", true, u.declineIntegrityConsent),
			u.button(&u.consentAccept, "Agree", true, u.acceptIntegrityConsent),
		)
	} else {
		footerActions = u.secondary(&u.consentDecline, "Back", true, u.declineIntegrityConsent)
	}

	return layout.Inset{Top: 24, Bottom: 24, Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.N.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(760))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			children := []layout.FlexChild{
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return u.scrollRows(gtx, contentRows)
				}),
			}
			if u.consentError != "" {
				children = append(children,
					layout.Rigid(layout.Spacer{Height: 12}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return launcherBorderedCard(gtx, 12, 0x291c1d, launcherDanger, false, u.label(13, u.consentError, launcherErrorInk))
					}),
				)
			}
			children = append(children,
				layout.Rigid(layout.Spacer{Height: 14}.Layout),
				layout.Rigid(footerActions),
			)
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (u *launcherUI) integritySettingsCard() layout.Widget {
	rows := []layout.Widget{
		u.headline(18, "Server Integrity"),
	}
	if u.session != nil && u.session.Welcome.RequiresIntegrityConsent() {
		reviewRow := func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, u.integrityBadgeRow()),
				layout.Rigid(layout.Spacer{Width: 12}.Layout),
				layout.Rigid(u.secondary(&u.reviewPolicy, "Review active policy", true, func() {
					u.openIntegrityConsent(false)
				})))
		}
		rows = append(rows, reviewRow)
	}
	entries := u.consents.list()
	if len(entries) == 0 {
		rows = append(rows, u.label(13, "No saved consents.", launcherMuted))
	} else {
		for _, entry := range entries {
			entry := entry
			btn := u.consentRevokeButton(entry.Server)
			date := "unknown date"
			if !entry.Record.AcceptedAt.IsZero() {
				date = entry.Record.AcceptedAt.Local().Format("2006-01-02")
			}
			meta := fmt.Sprintf("Mode: %s · Consented %s · %s", entry.Record.Mode, date, shortDigest(entry.Record.Digest))
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return launcherStack(gtx, u.label(13, entry.Server, launcherInk), u.label(12, meta, launcherMuted))
					}),
					layout.Rigid(layout.Spacer{Width: 12}.Layout),
					layout.Rigid(u.secondary(btn, "Revoke", true, func() {
						u.revokeIntegrityConsent(entry.Server)
					})))
			})
		}
	}
	return u.panel(rows...)
}

func (u *launcherUI) diagnosticsSettingsCard() layout.Widget {
	includeDump := func(gtx layout.Context) layout.Dimensions {
		if u.busy {
			gtx = gtx.Disabled()
		}
		check := material.CheckBox(u.theme, &u.includeCrashDump, "Include crash dump (.dmp)")
		check.Color = launcherColor(launcherInk)
		check.IconColor = launcherColor(launcherAccent)
		return check.Layout(gtx)
	}
	actions := u.actionPair(
		u.secondaryUtility(&u.settingsOpenLogs, "Open logs folder", true, u.openCurrentLogsFolder),
		u.secondary(&u.exportBundle, "Export logs", true, u.exportDiagnostics),
	)
	return u.panel(
		u.headline(18, "Diagnostics"),
		includeDump,
		actions,
	)
}

func (u *launcherUI) playRows() []layout.Widget {
	return []layout.Widget{u.playPanel, u.serverRosterCard, u.activityCard}
}

func (u *launcherUI) busyActionLabel(idle string) string {
	if !u.busy {
		return idle
	}
	switch {
	case u.gameRunning:
		return "Game running"
	case u.busyKind == "signin":
		return "Signing in…"
	case u.busyKind == "register":
		return "Creating account…"
	case u.busyKind == "prepare":
		return "Preparing…"
	case u.busyKind == "launch":
		return "Starting…"
	case u.busyKind == "update":
		return "Updating…"
	default:
		return idle
	}
}

func (u *launcherUI) playPanel(gtx layout.Context) layout.Dimensions {
	details := u.selectedServerRows()
	switch {
	case u.session != nil:
		details = append(details, u.label(13, "Signed in as "+u.identity.Account, launcherMuted))
		if u.savedGame == "" {
			details = append(details, u.label(13, "Game setup required", launcherAccent))
		}
		if src := formatServerSource(u.session.Welcome.Source); src != "" {
			details = append(details, u.label(12, "Server source: "+src, launcherMuted))
		}
		if badge := u.serverVersionBadgeRow(); badge != nil {
			details = append(details, badge)
		}
		if badge := u.integrityBadgeRow(); badge != nil {
			details = append(details, badge)
		}
	case u.server == "" && len(u.servers) > 0:
		details = append(details, u.label(13, "Select a server from the list below.", launcherMuted))
	case u.server == "":
		details = append(details, u.label(13, "Add a server to get started.", launcherMuted))
	case u.canContinueSaved():
		details = append(details, u.label(13, "Saved login for "+u.saved[u.server].Account, launcherMuted))
		if badge := u.serverVersionBadgeRow(); badge != nil {
			details = append(details, badge)
		}
	default:
		details = append(details, u.label(13, "Not signed in", launcherMuted))
		if badge := u.serverVersionBadgeRow(); badge != nil {
			details = append(details, badge)
		}
	}

	editing := u.addingServer || u.editingServer != nil
	var children []layout.FlexChild
	switch {
	case u.session != nil && u.savedGame == "":
		setupBtn := func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = min(gtx.Constraints.Max.X, gtx.Dp(140))
			return u.button(&u.play, u.busyActionLabel("Set up game"), !editing, func() {
				u.openPage("Settings")
				u.pendingFocus = &u.game
			})(gtx)
		}
		children = append(children, layout.Rigid(setupBtn))
		if u.session.Welcome.RequiresIntegrityConsent() {
			children = append(children,
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Rigid(u.secondary(&u.reviewPolicy, "Review policy", true, func() { u.openIntegrityConsent(false) })),
			)
		}
	case u.session != nil:
		playBtn := func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = min(gtx.Constraints.Max.X, gtx.Dp(140))
			return u.button(&u.play, u.busyActionLabel("Play"), !editing, u.playGame)(gtx)
		}
		children = append(children,
			layout.Rigid(playBtn),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(u.secondary(&u.settingsShortcut, "Game setup", true, func() { u.openPage("Settings") })),
		)
		if u.session.Welcome.RequiresIntegrityConsent() {
			children = append(children,
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Rigid(u.secondary(&u.reviewPolicy, "Review policy", true, func() { u.openIntegrityConsent(false) })),
			)
		}
	case u.server != "":
		signInBtn := func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = min(gtx.Constraints.Max.X, gtx.Dp(140))
			return u.button(&u.play, u.busyActionLabel("Sign in"), !editing, func() { u.openAuthModalFrom(false, &u.play) })(gtx)
		}
		children = append(children,
			layout.Rigid(signInBtn),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(u.secondary(&u.openCreateAccount, "Create account", !editing, func() { u.openAuthModalFrom(true, &u.openCreateAccount) })),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(u.secondary(&u.settingsShortcut, "Game setup", true, func() { u.openPage("Settings") })),
		)
	case len(u.servers) > 0:
		children = append(children,
			layout.Rigid(u.secondary(&u.play, "Add server", !editing, u.beginAddServer)),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(u.secondary(&u.settingsShortcut, "Game setup", true, func() { u.openPage("Settings") })),
		)
	default:
		addBtn := func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = min(gtx.Constraints.Max.X, gtx.Dp(140))
			return u.button(&u.play, u.busyActionLabel("Add server"), !editing, u.beginAddServer)(gtx)
		}
		children = append(children,
			layout.Rigid(addBtn),
			layout.Rigid(layout.Spacer{Width: 10}.Layout),
			layout.Rigid(u.secondary(&u.settingsShortcut, "Game setup", true, func() { u.openPage("Settings") })),
		)
	}
	actionRow := func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
		})
	}
	details = append(details, actionRow)
	return launcherBorderedCard(gtx, 22, launcherPanel, launcherCardBorder, true, func(gtx layout.Context) layout.Dimensions {
		return launcherStack(gtx, details...)
	})
}

func (u *launcherUI) activityCard(gtx layout.Context) layout.Dimensions {
	heading := func(gtx layout.Context) layout.Dimensions {
		copyLog := u.compactUtility(&u.copyActivity, "Copy log", u.activity != "", func() {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(u.activity))})
			u.status = "Activity log copied."
		})
		openLogs := u.compactUtility(&u.openLogs, "Open logs folder", true, u.openCurrentLogsFolder)
		title := material.Label(u.theme, 16, "Activity")
		title.Color = launcherColor(launcherInk)
		title.Font.Weight = font.SemiBold
		title.MaxLines = 1
		actions := func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(copyLog),
				layout.Rigid(layout.Spacer{Width: 6}.Layout),
				layout.Rigid(openLogs))
		}
		if gtx.Constraints.Max.X < gtx.Dp(270) {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(title.Layout),
				layout.Rigid(layout.Spacer{Height: 8}.Layout),
				layout.Rigid(actions))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, title.Layout),
			layout.Rigid(layout.Spacer{Width: 8}.Layout),
			layout.Rigid(actions))
	}
	logBody := strings.TrimRight(u.activity, "\r\n")
	if logBody == "" {
		idleText := "Select a server and sign in to play."
		if u.session != nil {
			if u.savedGame == "" {
				idleText = "Set up your game executable to play."
			} else {
				idleText = "Ready — select Play to start."
			}
		}
		emptyBody := func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 4}.Layout(gtx, u.label(13, idleText, launcherMuted))
		}
		return launcherBorderedCard(gtx, 16, launcherPanel, launcherCardBorder, false, func(gtx layout.Context) layout.Dimensions {
			if u.wide && u.page == "Connection" && u.playSplitFits {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(heading),
					layout.Rigid(layout.Spacer{Height: 12}.Layout),
					layout.Flexed(1, emptyBody),
				)
			}
			return launcherStack(gtx, heading, emptyBody)
		})
	}
	lines := strings.Split(logBody, "\n")
	well := func(gtx layout.Context) layout.Dimensions {
		return launcherBorderedCard(gtx, 12, launcherSurface, launcherCardBorder, false, func(gtx layout.Context) layout.Dimensions {
			if !u.wide || u.page != "Connection" || !u.playSplitFits {
				gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(180))
				gtx.Constraints.Min.Y = 0
			} else {
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
			}
			dims := material.List(u.theme, &u.activityList).Layout(gtx, len(lines), func(gtx layout.Context, i int) layout.Dimensions {
				l := material.Label(u.theme, 12, lines[i])
				l.Color = launcherColor(launcherInk)
				return layout.Inset{Bottom: 3}.Layout(gtx, l.Layout)
			})
			pos := u.activityList.Position
			overflows := pos.First > 0 || pos.Offset > 0 || pos.BeforeEnd
			if !overflows {
				u.activityList.ScrollToEnd = false
				u.activityStickEnd = true
				u.activityFollowPending = false
			} else if u.activityFollowPending {
				u.activityFollowPending = false
				u.activityStickEnd = true
				if !u.activityList.ScrollToEnd || pos.BeforeEnd {
					u.activityList.ScrollToEnd = true
					gtx.Execute(op.InvalidateCmd{})
				}
			} else {
				u.activityStickEnd = !pos.BeforeEnd
				if !u.activityStickEnd {
					u.activityList.ScrollToEnd = false
				}
			}
			return dims
		})
	}
	return launcherBorderedCard(gtx, 16, launcherPanel, launcherCardBorder, false, func(gtx layout.Context) layout.Dimensions {
		if u.wide && u.page == "Connection" && u.playSplitFits {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(heading),
				layout.Rigid(layout.Spacer{Height: 12}.Layout),
				layout.Flexed(1, well),
			)
		}
		return launcherStack(gtx, heading, well)
	})
}

func (u *launcherUI) saveSettings() {
	cfg := u.settings()
	cfg.Game = u.gamePath()
	cfg.LaunchArgs = u.launchArgs.Text()
	if _, err := launcherGameArgs(cfg.LaunchArgs); err != nil {
		u.failStatus(err.Error())
		return
	}
	if err := u.save(cfg); err != nil {
		u.failStatus(err.Error())
		return
	}
	u.savedGame = cfg.Game
	u.savedArgs = cfg.LaunchArgs
	if cfg.Game == "" {
		u.status = "Settings saved."
		return
	}
	u.runTask("prepare", "Preparing local client profile…", true, func(log io.Writer) (string, error) {
		if _, err := u.prepareClientProfile(cfg.Game, log); err != nil {
			return "", err
		}
		return "Settings saved. Local client profile ready.", nil
	})
}

func (u *launcherUI) reportButton() layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if u.copyReport.Clicked(gtx) {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(u.report))})
			u.reportCopied = true
		}
		label := "Copy report"
		if u.reportCopied {
			label = "Report copied"
		}
		b := material.Button(u.theme, &u.copyReport, label)
		b.Background, b.Color = launcherColor(launcherHover), launcherColor(launcherInk)
		b.CornerRadius, b.TextSize = 8, 14
		return b.Layout(gtx)
	}
}

func (u *launcherUI) footer(gtx layout.Context) layout.Dimensions {
	pendingUpdate := u.update != nil && !u.busy
	if u.status == "" && !pendingUpdate {
		return layout.Dimensions{}
	}
	return layout.Inset{Top: 12, Bottom: 12, Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		var rows []layout.Widget
		if pendingUpdate {
			r := u.update
			msg := "Update " + r.Version + " is ready."
			if u.gameRunning {
				msg = "Update " + r.Version + " is ready and will install after you close the game."
			} else if u.hasUnsavedSettings() || u.addingServer || u.editingServer != nil {
				msg = "Update " + r.Version + " is ready and will install once you finish editing."
			}
			updateLabel := u.label(13, msg, launcherAccent)
			canApplyNow := !u.gameRunning && !u.authModalOpen && !u.consentOpen && !u.noIntegrityOpen &&
				!u.addingServer && u.editingServer == nil && !u.hasUnsavedSettings()
			if canApplyNow {
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, updateLabel),
						layout.Rigid(layout.Spacer{Width: 12}.Layout),
						layout.Rigid(u.compactSecondary(&u.applyUpdateBtn, "Update now", true, u.applyPendingUpdateNow)))
				})
			} else {
				rows = append(rows, updateLabel)
			}
		}
		if u.status != "" {
			status := u.label(13, u.status, launcherMuted)
			if u.report != "" {
				rows = append(rows, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Flexed(1, status), layout.Rigid(layout.Spacer{Width: 12}.Layout), layout.Rigid(u.reportButton()))
				})
			} else {
				rows = append(rows, status)
			}
		}
		if u.showProgress {
			rows = append(rows, material.ProgressBar(u.theme, u.progress).Layout)
		}
		return launcherStack(gtx, rows...)
	})
}

func (u *launcherUI) scrollRows(gtx layout.Context, rows []layout.Widget) layout.Dimensions {
	gap := unit.Dp(12)
	if u.rosterVisible || u.session == nil {
		gap = 8
	}
	return material.List(u.theme, &u.list).Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		if i+1 == len(rows) {
			return rows[i](gtx)
		}
		return layout.Inset{Bottom: gap}.Layout(gtx, rows[i])
	})
}

func launcherCard(gtx layout.Context, padding unit.Dp, hex uint32, content layout.Widget) layout.Dimensions {
	return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := gtx.Constraints.Min
		paint.FillShape(gtx.Ops, launcherColor(hex), clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(8)).Op(gtx.Ops))
		return layout.Dimensions{Size: size}
	}, launcherInset(layout.UniformInset(padding), content))
}

func launcherBorderedCard(gtx layout.Context, padding unit.Dp, bgHex, borderHex uint32, watermark bool, content layout.Widget) layout.Dimensions {
	border := widget.Border{Color: launcherColor(borderHex), Width: 1, CornerRadius: 10}
	return border.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			size := gtx.Constraints.Min
			paint.FillShape(gtx.Ops, launcherColor(bgHex), clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(10)).Op(gtx.Ops))
			if watermark {
				drawHeroWatermark(gtx, size)
			}
			return layout.Dimensions{Size: size}
		}, launcherInset(layout.UniformInset(padding), content))
	})
}

func launcherInset(inset layout.Inset, content layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions { return inset.Layout(gtx, content) }
}

func launcherStack(gtx layout.Context, rows ...layout.Widget) layout.Dimensions {
	children := make([]layout.FlexChild, 0, len(rows))
	for i, row := range rows {
		if i > 0 {
			row = launcherInset(layout.Inset{Top: 8}, row)
		}
		children = append(children, layout.Rigid(row))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (u *launcherUI) panel(rows ...layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return launcherBorderedCard(gtx, 16, launcherPanel, launcherCardBorder, false, func(gtx layout.Context) layout.Dimensions { return launcherStack(gtx, rows...) })
	}
}

func (u *launcherUI) actionPair(first, second layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{}.Layout(gtx, layout.Flexed(1, first), layout.Rigid(layout.Spacer{Width: 8}.Layout), layout.Flexed(1, second))
	}
}

func (u *launcherUI) field(editor *widget.Editor, label string) layout.Widget {
	return u.input(editor, label, "Path to .exe")
}

func (u *launcherUI) input(editor *widget.Editor, label, hint string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if u.busy {
			gtx = gtx.Disabled()
		} else if editor.Submit {
			for {
				ev, ok := editor.Update(gtx)
				if !ok {
					break
				}
				if _, ok := ev.(widget.SubmitEvent); !ok {
					continue
				}
				switch {
				case u.editingServer != nil && editor == &u.serverName:
					if strings.TrimSpace(u.serverInput.Text()) == "" {
						u.pendingFocus = &u.serverInput
					} else {
						u.saveServerEdit()
					}
				case u.editingServer != nil && editor == &u.serverInput:
					u.saveServerEdit()
				case editor == &u.serverInput:
					u.chooseServer(editor.Text())
				case u.registering:
					switch {
					case editor == &u.account && u.password.Text() == "":
						u.pendingFocus = &u.password
						u.authList.ScrollTo(1)
					case editor == &u.password && u.confirm.Text() == "":
						u.pendingFocus = &u.confirm
						u.authList.ScrollTo(2)
					case editor == &u.confirm && u.invite.Text() == "":
						u.pendingFocus = &u.invite
						u.authList.ScrollTo(3)
					default:
						u.authenticate(launcherRegister)
					}
				default:
					if editor == &u.account && u.password.Text() == "" {
						u.pendingFocus = &u.password
						u.authList.ScrollTo(1)
					} else {
						u.authenticate(launcherSignIn)
					}
				}
				gtx.Execute(op.InvalidateCmd{})
				break
			}
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Rigid(u.label(13, label, launcherInk)),
			layout.Rigid(launcherInset(layout.Inset{Top: 4}, func(gtx layout.Context) layout.Dimensions {
				border := widget.Border{Color: launcherColor(launcherLine), Width: 1, CornerRadius: 8}
				if gtx.Focused(editor) {
					border.Color = launcherColor(launcherAccent)
				}
				e := material.Editor(u.theme, editor, hint)
				e.HintColor = launcherColor(launcherMuted)
				return border.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return launcherCard(gtx, 12, launcherSurface, e.Layout)
				})
			})))
	}
}

func (u *launcherUI) headline(size unit.Sp, text string) layout.Widget {
	l := material.Label(u.theme, size, text)
	l.Color = launcherColor(launcherInk)
	l.Font.Weight = font.SemiBold
	return l.Layout
}

func (u *launcherUI) label(size unit.Sp, text string, hex uint32) layout.Widget {
	l := material.Label(u.theme, size, text)
	l.Color = launcherColor(hex)
	return l.Layout
}

func (u *launcherUI) centeredLabel(size unit.Sp, value string, hex uint32) layout.Widget {
	l := material.Label(u.theme, size, value)
	l.Color, l.Alignment = launcherColor(hex), text.Middle
	return l.Layout
}

func (u *launcherUI) quietAction(c *widget.Clickable, label string, action func()) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if u.busy {
			gtx = gtx.Disabled()
		} else if c.Clicked(gtx) {
			action()
			gtx.Execute(op.InvalidateCmd{})
		}
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return c.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				semantic.Button.Add(gtx.Ops)
				ink := uint32(launcherMuted)
				if c.Hovered() || gtx.Focused(c) {
					ink = launcherInk
				}
				content := launcherInset(layout.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}, u.label(14, label, ink))
				if gtx.Focused(c) {
					border := widget.Border{Color: launcherColor(launcherAccent), Width: 1, CornerRadius: 8}
					return border.Layout(gtx, content)
				}
				return content(gtx)
			})
		})
	}
}

func (u *launcherUI) button(c *widget.Clickable, name string, enabled bool, action func()) layout.Widget {
	return u.styledButton(c, name, enabled, true, false, false, action)
}

func (u *launcherUI) secondary(c *widget.Clickable, name string, enabled bool, action func()) layout.Widget {
	return u.styledButton(c, name, enabled, false, false, false, action)
}

func (u *launcherUI) secondaryUtility(c *widget.Clickable, name string, enabled bool, action func()) layout.Widget {
	return u.styledButton(c, name, enabled, false, false, true, action)
}

func (u *launcherUI) compactSecondary(c *widget.Clickable, name string, enabled bool, action func()) layout.Widget {
	return u.styledButton(c, name, enabled, false, true, false, action)
}

func (u *launcherUI) compactUtility(c *widget.Clickable, name string, enabled bool, action func()) layout.Widget {
	return u.styledButton(c, name, enabled, false, true, true, action)
}

func (u *launcherUI) styledButton(c *widget.Clickable, name string, enabled, primary, compact, allowWhileBusy bool, action func()) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if !enabled || (u.busy && !allowWhileBusy) {
			gtx = gtx.Disabled()
		} else if c.Clicked(gtx) {
			action()
			gtx.Execute(op.InvalidateCmd{})
		}
		b := material.Button(u.theme, c, name)
		b.Background, b.Color = launcherColor(launcherControl), launcherColor(launcherInk)
		if !primary && c.Hovered() {
			b.Background = launcherColor(launcherHover)
		}
		if primary {
			b.Background, b.Color = launcherColor(launcherAccent), launcherColor(0x141518)
			b.Font.Weight = font.SemiBold
		}
		b.CornerRadius, b.TextSize = 8, 14
		b.Inset = layout.Inset{Top: 11, Bottom: 11, Left: 16, Right: 16}
		if compact {
			b.TextSize = 12
			b.Inset = layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}
		}
		if gtx.Focused(c) {
			border := widget.Border{Color: launcherColor(launcherInk), Width: 1, CornerRadius: 8}
			return border.Layout(gtx, b.Layout)
		}
		if !primary {
			border := widget.Border{Color: launcherColor(launcherLine), Width: 1, CornerRadius: 8}
			return border.Layout(gtx, b.Layout)
		}
		return b.Layout(gtx)
	}
}
