package photo

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}

// headerOnly is a PNG that says it is side pixels square and holds none.
func headerOnly(side uint32) []byte {
	chunk := []byte("IHDR")
	chunk = binary.BigEndian.AppendUint32(chunk, side)
	chunk = binary.BigEndian.AppendUint32(chunk, side)
	chunk = append(chunk, 8, 6, 0, 0, 0)
	b := []byte("\x89PNG\r\n\x1a\n")
	b = binary.BigEndian.AppendUint32(b, 13)
	b = append(b, chunk...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(chunk))
}

func TestRemade_DrawsASquareJpegWithNothingOfTheUpload(t *testing.T) {
	var said bytes.Buffer
	require.NoError(t, jpeg.Encode(&said, image.NewRGBA(image.Rect(0, 0, 40, 40)), nil))
	// An Exif segment, as a camera writes, after the start of the image.
	marked := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0x00, 0x0e}, "Exif\x00\x00where!"...)
	marked = append(marked, said.Bytes()[2:]...)

	for name, upload := range map[string][]byte{
		"jpeg with a place": marked,
		"small png":         pngOf(t, 8, 8, color.Black),
		"the largest":       pngOf(t, MaxUploadSide, MaxUploadSide, color.Black),
	} {
		t.Run(name, func(t *testing.T) {
			out, err := remade(upload)
			require.NoError(t, err)
			size, err := jpeg.DecodeConfig(bytes.NewReader(out))
			require.NoError(t, err)
			assert.Equal(t, image.Pt(Side, Side), image.Pt(size.Width, size.Height))
			assert.NotContains(t, string(out), "where!")
			assert.NotContains(t, string(out), "Exif")
		})
	}
}

func TestRemade_DrawsWhatIsClearOnWhite(t *testing.T) {
	out, err := remade(pngOf(t, 16, 16, color.NRGBA{}))
	require.NoError(t, err)
	img, err := jpeg.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	r, g, b, _ := img.At(Side/2, Side/2).RGBA()
	assert.Equal(t, []uint32{0xffff, 0xffff, 0xffff}, []uint32{r, g, b})
}

func TestRemade_Refuses(t *testing.T) {
	for name, c := range map[string]struct {
		upload []byte
		want   error
	}{
		"nothing":              {nil, ErrType},
		"a gif":                {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00"), ErrType},
		"too many bytes":       {make([]byte, MaxUploadBytes+1), ErrTooLarge},
		"too many pixels":      {headerOnly(MaxUploadSide + 1), ErrTooLarge},
		"a huge header":        {headerOnly(30000), ErrTooLarge},
		"not square":           {pngOf(t, 8, 9, color.Black), ErrNotSquare},
		"a header and no more": {headerOnly(8), ErrUnreadable},
		"a torn webp":          {[]byte("RIFF\x10\x00\x00\x00WEBPVP8 "), ErrUnreadable},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := remade(c.upload)
			require.ErrorIs(t, err, c.want)
			assert.Nil(t, out)
		})
	}
}

// TestRemade_RefusesAJpegOfManyScans: a small file that says the whole
// picture over and over is refused before it is decoded.
func TestRemade_RefusesAJpegOfManyScans(t *testing.T) {
	var b bytes.Buffer
	require.NoError(t, jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)), nil))
	whole := b.Bytes()
	at := bytes.Index(whole, []byte{0xff, 0xda})
	scan := whole[at : len(whole)-2]
	many := append(bytes.Clone(whole[:at]), bytes.Repeat(scan, maxScans+1)...)
	many = append(many, 0xff, 0xd9)

	_, err := remade(many)
	assert.ErrorIs(t, err, ErrTooManyScans)
}
