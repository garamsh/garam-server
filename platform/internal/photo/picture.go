package photo

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

const (
	quality = 85
	// maxScans is the most scans of a JPEG taken. Each is a pass over the
	// whole picture and an empty one costs a few bytes, and an encoder
	// writes about ten.
	maxScans = 20
)

// startOfScan is the marker that begins each. A coded picture never holds
// it elsewhere, so counting it in the bytes counts no scan too few.
var startOfScan = []byte{0xff, 0xda}

// codec picks the decoder by the bytes' own signature, never by what the
// request calls them.
func codec(b []byte) (
	func(io.Reader) (image.Image, error), func(io.Reader) (image.Config, error), error,
) {
	switch {
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return jpeg.Decode, jpeg.DecodeConfig, nil
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return png.Decode, png.DecodeConfig, nil
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return webp.Decode, webp.DecodeConfig, nil
	}
	return nil, nil, ErrType
}

// remade is upload as the photo kept: decoded, drawn at Side on white and
// written again, so that nothing of the upload but its pixels is left. The
// size its header says is read before any pixel is.
func remade(upload []byte) ([]byte, error) {
	if len(upload) > MaxUploadBytes {
		return nil, ErrTooLarge
	}
	decode, header, err := codec(upload)
	if err != nil {
		return nil, err
	}
	size, err := header(bytes.NewReader(upload))
	switch {
	case err != nil:
		return nil, ErrUnreadable
	case size.Width > MaxUploadSide || size.Height > MaxUploadSide:
		return nil, ErrTooLarge
	case size.Width != size.Height || size.Width < 1:
		return nil, ErrNotSquare
	case bytes.HasPrefix(upload, []byte("\xff\xd8")) && bytes.Count(upload, startOfScan) > maxScans:
		return nil, ErrTooManyScans
	}
	from, err := decode(bytes.NewReader(upload))
	if err != nil {
		return nil, ErrUnreadable
	}
	to := image.NewRGBA(image.Rect(0, 0, Side, Side))
	draw.Draw(to, to.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(to, to.Bounds(), from, from.Bounds(), draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, to, &jpeg.Options{Quality: quality}); err != nil {
		return nil, ErrUnreadable
	}
	return out.Bytes(), nil
}
