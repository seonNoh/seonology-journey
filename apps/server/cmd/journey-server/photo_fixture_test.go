package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"testing"
)

func fixtureJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewYCbCr(image.Rect(0, 0, 4000, 3000), image.YCbCrSubsampleRatio420)
	for y := range 3000 {
		for x := range 4000 {
			img.Y[img.YOffset(x, y)] = uint8(40 + (x/21+y/13+x*y%37)%155)
			if x%2 == 0 && y%2 == 0 {
				chroma := img.COffset(x, y)
				img.Cb[chroma] = uint8(88 + x/28%80)
				img.Cr[chroma] = uint8(88 + y/19%80)
			}
		}
	}
	var jpegBytes bytes.Buffer
	must(t, jpeg.Encode(&jpegBytes, img, &jpeg.Options{Quality: 86}))
	var header bytes.Buffer
	header.Write(jpegBytes.Bytes()[:2])
	header.Write([]byte{0xff, 0xe1})
	exif := fixtureExif()
	header.Write(binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2)))
	header.Write(exif)
	header.Write(jpegBytes.Bytes()[2:])
	return header.Bytes()
}

type exifField struct {
	tag, kind uint16
	count     uint32
	value     uint32
}

func fixtureExif() []byte {
	const root, sub, gps, date, offset, lat, lng = 8, 50, 80, 134, 154, 161, 185
	var data bytes.Buffer
	data.WriteString("II")
	put16 := func(value uint16) { data.Write(binary.LittleEndian.AppendUint16(nil, value)) }
	put32 := func(value uint32) { data.Write(binary.LittleEndian.AppendUint32(nil, value)) }
	put16(42)
	put32(root)
	directory := func(fields ...exifField) {
		put16(uint16(len(fields)))
		for _, f := range fields {
			put16(f.tag)
			put16(f.kind)
			put32(f.count)
			put32(f.value)
		}
		put32(0)
	}
	directory(exifField{0x0112, 3, 1, 6}, exifField{0x8769, 4, 1, sub}, exifField{0x8825, 4, 1, gps})
	directory(exifField{0x9003, 2, 20, date}, exifField{0x9011, 2, 7, offset})
	directory(exifField{1, 2, 2, 'N'}, exifField{2, 5, 3, lat}, exifField{3, 2, 2, 'E'}, exifField{4, 5, 3, lng})
	data.WriteString("2026:11:29 10:30:00\x00")
	data.WriteString("+09:00\x00")
	for _, part := range []uint32{35, 1, 30, 1, 0, 1, 139, 1, 30, 1, 0, 1} {
		put32(part)
	}
	return append([]byte("Exif\x00\x00"), data.Bytes()...)
}
