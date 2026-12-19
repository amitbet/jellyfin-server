// Package imaging holds pure image math shared by the stream builder and
// the image controller.
//
// Port of MediaBrowser.Model/Drawing/DrawingUtils.cs and ImageDimensions.cs.
package imaging

import "math"

// Size is MediaBrowser.Model/Drawing/ImageDimensions.
type Size struct{ Width, Height int }

// ToInt32 is Convert.ToInt32(double): round half to even.
func ToInt32(v float64) int { return int(math.RoundToEven(v)) }

func newWidth(curH, curW, newH int) int {
	return ToInt32(float64(newH) / float64(curH) * float64(curW))
}
func newHeight(curH, curW, newW int) int {
	return ToInt32(float64(newW) / float64(curW) * float64(curH))
}

// Resize is DrawingUtils.Resize: fixed width/height win, then the max
// bounds scale proportionally.
func Resize(size Size, width, height, maxWidth, maxHeight int) Size {
	w, h := size.Width, size.Height
	switch {
	case width > 0 && height > 0:
		w, h = width, height
	case height > 0:
		w = newWidth(h, w, height)
		h = height
	case width > 0:
		h = newHeight(h, w, width)
		w = width
	}
	if maxHeight > 0 && maxHeight < h {
		w = newWidth(h, w, maxHeight)
		h = maxHeight
	}
	if maxWidth > 0 && maxWidth < w {
		h = newHeight(h, w, maxWidth)
		w = maxWidth
	}
	return Size{w, h}
}

// ResizeFill is DrawingUtils.ResizeFill: the smallest size covering
// fillWidth x fillHeight while keeping the aspect ratio (never upscales).
func ResizeFill(size Size, fillWidth, fillHeight int) Size {
	if fillWidth == 0 && fillHeight == 0 {
		return size
	}
	if fillWidth == 0 {
		fillWidth = 1
	}
	if fillHeight == 0 {
		fillHeight = 1
	}
	wr := float64(size.Width) / float64(fillWidth)
	hr := float64(size.Height) / float64(fillHeight)
	scale := math.Min(wr, hr)
	if scale < 1 {
		return size
	}
	return Size{ToInt32(math.Ceil(float64(size.Width) / scale)), ToInt32(math.Ceil(float64(size.Height) / scale))}
}
