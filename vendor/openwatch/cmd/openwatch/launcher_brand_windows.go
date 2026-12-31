// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build owclient

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

const (
	launcherMarkRingHex = 0xffb21c
	launcherMarkTileHex = 0x121418
)

var (
	launcherMarkOnce     sync.Once
	launcherMarkImgOp    paint.ImageOp
	launcherMarkPNGSmall []byte
	launcherMarkPNGBig   []byte
	launcherIconApplied  atomic.Uintptr
)

func initLauncherMark() {
	launcherMarkOnce.Do(func() {
		hi := renderOpenWatchMarkRGBA(128, 4)
		launcherMarkImgOp = paint.NewImageOp(hi)
		launcherMarkImgOp.Filter = paint.FilterLinear
		launcherMarkPNGSmall = encodeMarkPNG(renderOpenWatchMarkRGBA(32, 4))
		launcherMarkPNGBig = encodeMarkPNG(hi)
	})
}

func encodeMarkPNG(img *image.NRGBA) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func distSeg(px, py, x1, y1, x2, y2 float64) float64 {
	dx, dy := x2-x1, y2-y1
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-x1, py-y1)
	}
	t := ((px-x1)*dx + (py-y1)*dy) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(x1+t*dx), py-(y1+t*dy))
}

// renderOpenWatchMarkRGBA rasterizes the OpenWatch Ring + Chevron community mark (docs/assets/openwatch-mark.svg)
// with supersampled anti-aliasing so the UI mark and Win32 window icon share identical vector geometry.
func renderOpenWatchMarkRGBA(size, supersample int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	invN := 1.0 / float64(supersample*supersample)
	scale := 40.0 / float64(size)
	step := 1.0 / float64(supersample)
	half := 0.5 * step
	arcDeg := 360.0 * 60.0 / (2.0 * math.Pi * 13.0)

	const (
		tileR, tileG, tileB = float64(0x12), float64(0x14), float64(0x18)
		ringR, ringG, ringB = float64(0xff), float64(0xb2), float64(0x1c)
		chevR, chevG, chevB = float64(0xff), float64(0xff), float64(0xff)
	)

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var rAcc, gAcc, bAcc, aAcc float64
			for sy := 0; sy < supersample; sy++ {
				y := (float64(py) + float64(sy)*step + half) * scale
				for sx := 0; sx < supersample; sx++ {
					x := (float64(px) + float64(sx)*step + half) * scale
					cx := min(max(x, 9.0), 31.0)
					cy := min(max(y, 9.0), 31.0)
					if (x-cx)*(x-cx)+(y-cy)*(y-cy) > 81.0 {
						continue
					}
					aAcc += 1.0
					if min(distSeg(x, y, 15.2, 25.6, 20.0, 14.4), distSeg(x, y, 20.0, 14.4, 24.8, 25.6)) <= 1.6 {
						rAcc += chevR
						gAcc += chevG
						bAcc += chevB
					} else {
						dx, dy := x-20.0, y-20.0
						dist := math.Hypot(dx, dy)
						if math.Abs(dist-13.0) <= 2.0 {
							ang := math.Mod(math.Atan2(dy, dx)*180.0/math.Pi+62.0+720.0, 360.0)
							if ang <= arcDeg {
								rAcc += ringR
								gAcc += ringG
								bAcc += ringB
								continue
							}
						}
						rAcc += tileR
						gAcc += tileG
						bAcc += tileB
					}
				}
			}
			if aAcc > 0 {
				img.SetNRGBA(px, py, color.NRGBA{
					R: uint8(min(255.0, math.Round(rAcc/aAcc))),
					G: uint8(min(255.0, math.Round(gAcc/aAcc))),
					B: uint8(min(255.0, math.Round(bAcc/aAcc))),
					A: uint8(min(255.0, math.Round(255.0*aAcc*invN))),
				})
			}
		}
	}
	return img
}

// openWatchMarkWidget draws the crisp anti-aliased OpenWatch Ring + Chevron mark at sizeDp x sizeDp.
func openWatchMarkWidget(sizeDp unit.Dp) layout.Widget {
	initLauncherMark()
	return func(gtx layout.Context) layout.Dimensions {
		px := max(1, gtx.Dp(sizeDp))
		srcSize := launcherMarkImgOp.Size()
		scale := float32(px) / float32(srcSize.X)
		stack := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scale, scale))).Push(gtx.Ops)
		launcherMarkImgOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		stack.Pop()
		return layout.Dimensions{Size: image.Pt(px, px)}
	}
}

// drawHeroWatermark paints a subtle concentric arc motif on the right edge of the Evolution C server spotlight card.
func drawHeroWatermark(gtx layout.Context, size image.Point) {
	if size.X < gtx.Dp(260) || size.Y < gtx.Dp(80) {
		return
	}
	clipStack := clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(10)).Push(gtx.Ops)
	defer clipStack.Pop()
	cx := float32(size.X) - float32(gtx.Dp(44))
	cy := float32(gtx.Dp(46))
	subtle := color.NRGBA{R: 0xff, G: 0xb2, B: 0x1c, A: 14}
	ring := func(r, width, startDeg, endDeg float32) {
		var path clip.Path
		path.Begin(gtx.Ops)
		steps := 36
		for i := 0; i <= steps; i++ {
			rad := float64(startDeg+(endDeg-startDeg)*float32(i)/float32(steps)) * math.Pi / 180.0
			pt := f32.Pt(cx+r*float32(math.Cos(rad)), cy+r*float32(math.Sin(rad)))
			if i == 0 {
				path.MoveTo(pt)
			} else {
				path.LineTo(pt)
			}
		}
		paint.FillShape(gtx.Ops, subtle, clip.Stroke{Path: path.End(), Width: width}.Op())
	}
	ring(float32(gtx.Dp(54)), float32(gtx.Dp(2)), 110, 270)
	ring(float32(gtx.Dp(78)), float32(gtx.Dp(2)), 95, 255)
	ring(float32(gtx.Dp(104)), float32(gtx.Dp(1)), 120, 240)
}

// applyLauncherWindowIcon asynchronously binds the OpenWatch Ring + Chevron icon to the live Win32 window
// (taskbar, Alt-Tab, and system menu). Must never use synchronous SendMessageW from Gio's Win32ViewEvent
// goroutine because Gio dispatches Win32ViewEvent before starting the HWND's GetMessage loop.
func applyLauncherWindowIcon(hwnd uintptr) {
	if hwnd == 0 || launcherIconApplied.Swap(hwnd) == hwnd {
		return
	}
	go func() {
		user32 := syscall.NewLazyDLL("user32.dll")
		kernel32 := syscall.NewLazyDLL("kernel32.dll")
		getModuleHandleW := kernel32.NewProc("GetModuleHandleW")
		loadImageW := user32.NewProc("LoadImageW")
		getSystemMetrics := user32.NewProc("GetSystemMetrics")
		createIconFromResourceEx := user32.NewProc("CreateIconFromResourceEx")
		sendNotifyMessageW := user32.NewProc("SendNotifyMessageW")

		const (
			wmSetIcon       = 0x0080
			iconSmall       = 0
			iconBig         = 1
			imageIcon       = 1
			lrDefaultColor  = 0x00000000
			lrShared        = 0x00008000
			smCxIcon        = 11
			smCyIcon        = 12
			smCxSmIcon      = 49
			smCySmIcon      = 50
			winIconResource = 1
		)

		hMod, _, _ := getModuleHandleW.Call(0)
		bigW, _, _ := getSystemMetrics.Call(smCxIcon)
		bigH, _, _ := getSystemMetrics.Call(smCyIcon)
		smallW, _, _ := getSystemMetrics.Call(smCxSmIcon)
		smallH, _, _ := getSystemMetrics.Call(smCySmIcon)
		if bigW == 0 {
			bigW, bigH = 32, 32
		}
		if smallW == 0 {
			smallW, smallH = 16, 16
		}

		hBig, _, _ := loadImageW.Call(hMod, winIconResource, imageIcon, bigW, bigH, lrDefaultColor|lrShared)
		hSmall, _, _ := loadImageW.Call(hMod, winIconResource, imageIcon, smallW, smallH, lrDefaultColor|lrShared)

		if hBig == 0 || hSmall == 0 {
			initLauncherMark()
			if hBig == 0 && len(launcherMarkPNGBig) > 0 {
				hBig, _, _ = createIconFromResourceEx.Call(
					uintptr(unsafe.Pointer(&launcherMarkPNGBig[0])),
					uintptr(len(launcherMarkPNGBig)),
					1,
					0x00030000,
					bigW,
					bigH,
					lrDefaultColor,
				)
			}
			if hSmall == 0 && len(launcherMarkPNGSmall) > 0 {
				hSmall, _, _ = createIconFromResourceEx.Call(
					uintptr(unsafe.Pointer(&launcherMarkPNGSmall[0])),
					uintptr(len(launcherMarkPNGSmall)),
					1,
					0x00030000,
					smallW,
					smallH,
					lrDefaultColor,
				)
			}
		}
		if hBig != 0 {
			sendNotifyMessageW.Call(hwnd, wmSetIcon, iconBig, hBig)
		}
		if hSmall != 0 {
			sendNotifyMessageW.Call(hwnd, wmSetIcon, iconSmall, hSmall)
		}
	}()
}
