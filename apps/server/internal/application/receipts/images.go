package receipts

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // image.Decode에 형식 등록

	_ "github.com/gen2brain/webp" // image.Decode에 형식 등록
	"golang.org/x/image/draw"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

const (
	maxImageEdge   = 2400
	jpegQuality    = 85
	maxImagePixels = 64_000_000
	mimeJPEG       = "image/jpeg"

	// 높이가 너비의 2.5배를 넘으면 너비의 2.2배 높이로 자르고 12%씩 겹친다.
	sliceWidth    = maxImageEdge * 10 / 22
	overlapDivide = 100
	overlap       = 12
)

// decoding은 파드에서 한 번에 사진 한 장만 디코딩하게 한다. 압축을 푼 큰 사진은 200MB를 넘을 수 있다.
var decoding = make(chan struct{}, 1)

// part는 모델에 보내는 파일 하나이다. page는 원래 스캔의 쪽 번호이다.
type part struct {
	Page
	page int
}

// loadParts는 쪽을 차례로 읽어 모델에 보낼 파일로 바꾸고, 사진의 크기와 해시를 files에 채운다.
// 사진은 항상 다시 인코딩하므로 EXIF의 위치가 모델에 전달되지 않는다.
func (s *Service) loadParts(ctx context.Context, files []ScanFile) ([]part, error) {
	var parts []part
	for i := range files {
		data, err := s.loadFile(ctx, files[i])
		if err != nil {
			return nil, err
		}
		if files[i].MIMEType == mimePDF {
			parts = append(parts, part{Page{MIMEType: mimePDF, Data: data}, files[i].Page})
			continue
		}
		prepared, err := prepareImage(ctx, data)
		if err != nil {
			return nil, err
		}
		bounds := prepared.size
		files[i].WidthPX, files[i].HeightPX, files[i].DHash = &bounds.X, &bounds.Y, &prepared.hash
		for _, slice := range prepared.slices {
			parts = append(parts, part{Page{MIMEType: mimeJPEG, Data: slice}, files[i].Page})
		}
	}
	return parts, nil
}

// loadFile은 등록할 때 받은 크기와 SHA-256이 실제 파일과 같은지 확인한다.
func (s *Service) loadFile(ctx context.Context, file ScanFile) ([]byte, error) {
	content, err := s.Storage.GetObjectContent(ctx, file.R2Key, nil, file.ByteSize)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return nil, failFileMissing
	case errors.Is(err, domain.ErrValidation): // 등록한 크기보다 크다
		return nil, failImage
	case err != nil:
		return nil, storageError(err)
	}
	sum := sha256.Sum256(content.Bytes)
	if int64(len(content.Bytes)) != file.ByteSize || hex.EncodeToString(sum[:]) != file.SHA256Hex ||
		file.MIMEType == mimePDF && !bytes.HasPrefix(content.Bytes, []byte("%PDF-")) {
		return nil, failImage
	}
	return content.Bytes, nil
}

// plainJPEG은 자르지 않은 한 장의 JPEG이다. 예약표 인식에 쓴다.
func plainJPEG(ctx context.Context, data []byte) ([]byte, error) {
	select {
	case decoding <- struct{}{}:
		defer func() { <-decoding }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	source, orientation, err := decodeImage(data)
	if err != nil {
		return nil, err
	}
	return encodeJPEG(orient(scale(source, fit(source.Bounds().Size(), maxImageEdge)), orientation))
}

type preparedImage struct {
	size   image.Point // 바로 세운 원본의 크기
	hash   uint64
	slices [][]byte // JPEG. 긴 영수증이 아니면 하나
}

func prepareImage(ctx context.Context, data []byte) (preparedImage, error) {
	select {
	case decoding <- struct{}{}:
		defer func() { <-decoding }()
	case <-ctx.Done():
		return preparedImage{}, ctx.Err()
	}
	source, orientation, err := decodeImage(data)
	if err != nil {
		return preparedImage{}, err
	}
	size := source.Bounds().Size()
	if orientation >= 5 {
		size.X, size.Y = size.Y, size.X
	}
	long := size.Y*2 > size.X*5
	target := fit(size, maxImageEdge)
	if long {
		// 자른 조각의 긴 변이 2,400px이 되도록 너비를 기준으로 줄인다. 전체 높이를 기준으로 줄이면 글자를 읽을 수 없다.
		target = size
		if size.X > sliceWidth {
			target = image.Pt(sliceWidth, max(1, size.Y*sliceWidth/size.X))
		}
	}
	if orientation >= 5 {
		target.X, target.Y = target.Y, target.X
	}
	upright := orient(scale(source, target), orientation)
	prepared := preparedImage{size: size, hash: differenceHash(upright)}
	bounds := upright.Bounds()
	height := bounds.Dy()
	if long {
		height = sliceHeight(bounds.Dx(), bounds.Dy())
	}
	for _, area := range slicesOf(bounds, height) {
		encoded, err := encodeJPEG(upright.SubImage(area))
		if err != nil {
			return preparedImage{}, err
		}
		prepared.slices = append(prepared.slices, encoded)
	}
	return prepared, nil
}

func decodeImage(data []byte) (image.Image, int, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > maxImagePixels {
		return nil, 0, failImage
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, failImage
	}
	return source, exifOrientation(data, format), nil
}

func encodeJPEG(source image.Image) ([]byte, error) {
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, source, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("encode receipt image: %w", err)
	}
	return buffer.Bytes(), nil
}

func fit(size image.Point, edge int) image.Point {
	longest := max(size.X, size.Y)
	if longest <= edge {
		return size
	}
	return image.Pt(max(1, size.X*edge/longest), max(1, size.Y*edge/longest))
}

// sliceHeight는 한 쪽을 10조각까지만 자르도록 높이를 정한다.
func sliceHeight(width, height int) int {
	slice := width * 22 / 10
	// 조각이 n개이면 전체 높이는 slice × (1 + 0.88 × (n - 1))이다. 간격마다 버리는 1픽셀 미만을 더한다.
	least := (height+maxScanFiles-1)*overlapDivide/(overlapDivide+(overlapDivide-overlap)*(maxScanFiles-1)) + 1
	return max(slice, least, 1)
}

func slicesOf(bounds image.Rectangle, height int) []image.Rectangle {
	step := max(1, height*(overlapDivide-overlap)/overlapDivide)
	var areas []image.Rectangle
	for top := bounds.Min.Y; ; top += step {
		bottom := min(top+height, bounds.Max.Y)
		areas = append(areas, image.Rect(bounds.Min.X, top, bounds.Max.X, bottom))
		if bottom == bounds.Max.Y {
			return areas
		}
	}
}

// halve는 답이 잘린 사진 한 장을 위아래로 나눈다. 더 나눌 수 없으면 거짓이다.
func halve(ctx context.Context, whole part) (top, bottom part, ok bool) {
	if whole.MIMEType == mimePDF {
		return part{}, part{}, false
	}
	select {
	case decoding <- struct{}{}:
		defer func() { <-decoding }()
	case <-ctx.Done():
		return part{}, part{}, false
	}
	source, _, err := decodeImage(whole.Data)
	if err != nil || source.Bounds().Dy() < 400 {
		return part{}, part{}, false
	}
	bounds := source.Bounds()
	upright := scale(source, bounds.Size())
	// 두 조각이 12% 겹치는 높이
	areas := slicesOf(upright.Bounds(), bounds.Dy()*overlapDivide/(2*overlapDivide-overlap)+1)
	halves := make([]part, 0, 2)
	for _, area := range areas[:min(2, len(areas))] {
		encoded, err := encodeJPEG(upright.SubImage(area))
		if err != nil {
			return part{}, part{}, false
		}
		halves = append(halves, part{Page{MIMEType: mimeJPEG, Data: encoded}, whole.page})
	}
	if len(halves) != 2 {
		return part{}, part{}, false
	}
	return halves[0], halves[1], true
}

// scale은 투명한 곳을 흰색으로 채우고 크기를 바꾼다. 절반보다 작게 줄일 때는 먼저 평균을 내어 작은 글자가 끊기지 않게 한다.
func scale(source image.Image, size image.Point) *image.RGBA {
	bounds := source.Bounds()
	if ratio := min(bounds.Dx()/size.X, bounds.Dy()/size.Y); ratio >= 2 {
		source = average(source, ratio)
		bounds = source.Bounds()
	}
	scaled := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(scaled, scaled.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if bounds.Size() == size {
		draw.Draw(scaled, scaled.Bounds(), source, bounds.Min, draw.Over)
	} else {
		draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), source, bounds, draw.Over, nil)
	}
	return scaled
}

// average는 ratio×ratio칸의 평균으로 줄인다. 메모리를 아끼려고 ratio줄씩 읽는다.
func average(source image.Image, ratio int) *image.RGBA {
	bounds := source.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, bounds.Dx()/ratio, bounds.Dy()/ratio))
	strip := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), ratio))
	area := ratio * ratio
	for y := range out.Rect.Dy() {
		draw.Draw(strip, strip.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(strip, strip.Rect, source, image.Pt(bounds.Min.X, bounds.Min.Y+y*ratio), draw.Over)
		for x := range out.Rect.Dx() {
			var sum [3]int
			for row := range ratio {
				line := strip.Pix[row*strip.Stride+x*ratio*4:]
				for column := range ratio {
					for channel := range sum {
						sum[channel] += int(line[column*4+channel])
					}
				}
			}
			pixel := out.Pix[out.PixOffset(x, y):]
			for channel := range sum {
				pixel[channel] = uint8((sum[channel] + area/2) / area)
			}
			pixel[3] = 0xff
		}
	}
	return out
}

// differenceHash는 9×8로 줄인 밝기에서 오른쪽 칸이 더 어두운지를 64비트로 만든다.
func differenceHash(source image.Image) uint64 {
	small := scale(source, image.Pt(9, 8))
	brightness := func(x, y int) int {
		pixel := small.Pix[small.PixOffset(x, y):]
		return 299*int(pixel[0]) + 587*int(pixel[1]) + 114*int(pixel[2])
	}
	var hash uint64
	for y := range 8 {
		for x := range 8 {
			hash <<= 1
			if brightness(x, y) > brightness(x+1, y) {
				hash |= 1
			}
		}
	}
	return hash
}

// orient는 EXIF의 방향대로 사진을 세운다. 다시 인코딩하면 EXIF가 사라지므로 픽셀을 직접 옮긴다.
func orient(source *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return source
	}
	width, height := source.Rect.Dx(), source.Rect.Dy()
	size := image.Pt(width, height)
	if orientation >= 5 {
		size = image.Pt(height, width)
	}
	out := image.NewRGBA(image.Rectangle{Max: size})
	for y := range height {
		for x := range width {
			toX, toY := x, y
			switch orientation {
			case 2:
				toX = width - 1 - x
			case 3:
				toX, toY = width-1-x, height-1-y
			case 4:
				toY = height - 1 - y
			case 5:
				toX, toY = y, x
			case 6:
				toX, toY = height-1-y, x
			case 7:
				toX, toY = height-1-y, width-1-x
			case 8:
				toX, toY = y, width-1-x
			}
			copy(out.Pix[out.PixOffset(toX, toY):][:4], source.Pix[source.PixOffset(x, y):][:4])
		}
	}
	return out
}

// exifOrientation은 방향 태그만 읽는다. 없거나 읽을 수 없으면 1이다.
func exifOrientation(data []byte, format string) int {
	tiff := exifData(data, format)
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if string(tiff[:2]) == "MM" {
		order = binary.BigEndian
	} else if string(tiff[:2]) != "II" {
		return 1
	}
	start := uint64(order.Uint32(tiff[4:]))
	if start+2 > uint64(len(tiff)) {
		return 1
	}
	entries := tiff[start+2:]
	for range order.Uint16(tiff[start:]) {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x0112 {
			if value := int(order.Uint16(entries[8:])); value >= 1 && value <= 8 {
				return value
			}
			break
		}
		entries = entries[12:]
	}
	return 1
}

func exifData(data []byte, format string) []byte {
	header := []byte("Exif\x00\x00")
	switch format {
	case "jpeg":
		for rest := data[2:]; len(rest) >= 4 && rest[0] == 0xff; {
			if rest[1] == 0xff {
				rest = rest[1:]
				continue
			}
			size := int(binary.BigEndian.Uint16(rest[2:]))
			if rest[1] == 0xda || rest[1] == 0xd9 || size < 2 || size+2 > len(rest) {
				break
			}
			if segment := rest[4 : size+2]; rest[1] == 0xe1 && bytes.HasPrefix(segment, header) {
				return segment[len(header):]
			}
			rest = rest[size+2:]
		}
	case "png":
		for rest := data[8:]; len(rest) >= 12; {
			size := uint64(binary.BigEndian.Uint32(rest))
			if size > uint64(len(rest)-12) {
				break
			}
			if string(rest[4:8]) == "eXIf" {
				return rest[8 : 8+size]
			}
			rest = rest[size+12:]
		}
	case "webp":
		for rest := data[12:]; len(rest) >= 8; {
			size := uint64(binary.LittleEndian.Uint32(rest[4:]))
			padded := size + size%2
			if size > uint64(len(rest)-8) || padded > uint64(len(rest)-8) {
				break
			}
			if string(rest[:4]) == "EXIF" {
				return bytes.TrimPrefix(rest[8:8+size], header)
			}
			rest = rest[8+padded:]
		}
	}
	return nil
}
