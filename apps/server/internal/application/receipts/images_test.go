package receipts

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"math/bits"
	"testing"
)

func sizeOf(t *testing.T, data []byte) image.Point {
	t.Helper()
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	must(t, err)
	return image.Pt(config.Width, config.Height)
}

func TestPrepareImageLimitsEdge(t *testing.T) {
	prepared, err := prepareImage(t.Context(), photo(t, 1500, 3000, 1))
	must(t, err)
	if len(prepared.slices) != 1 || sizeOf(t, prepared.slices[0]) != image.Pt(1200, 2400) || prepared.size != image.Pt(1500, 3000) {
		t.Errorf("조각 %d개, 크기 %v", len(prepared.slices), sizeOf(t, prepared.slices[0]))
	}
}

func TestPrepareImageSlicesLongReceipt(t *testing.T) {
	prepared, err := prepareImage(t.Context(), photo(t, 400, 3000, 1))
	must(t, err)
	// 조각 높이 880, 간격 774
	if len(prepared.slices) != 4 {
		t.Fatalf("조각 %d개", len(prepared.slices))
	}
	for i, slice := range prepared.slices[:3] {
		if got := sizeOf(t, slice); got != image.Pt(400, 880) {
			t.Errorf("%d번 조각 %v", i+1, got)
		}
	}
	if last := sizeOf(t, prepared.slices[3]); last != image.Pt(400, 3000-3*774) {
		t.Errorf("마지막 조각 %v", last)
	}
}

func TestSlicesCoverWithinLimit(t *testing.T) {
	for _, size := range []image.Point{{100, 251}, {100, 1999}, {50, 30000}, {1, 1000}, {1090, 60000}} {
		height := sliceHeight(size.X, size.Y)
		areas := slicesOf(image.Rectangle{Max: size}, height)
		if len(areas) > maxScanFiles || areas[0].Min.Y != 0 || areas[len(areas)-1].Max.Y != size.Y {
			t.Errorf("%v: 조각 %d개", size, len(areas))
		}
		for i := 1; i < len(areas); i++ {
			if shared := areas[i-1].Max.Y - areas[i].Min.Y; shared*100 < height*12 {
				t.Errorf("%v: %d번 조각이 %d만큼만 겹칩니다. 높이 %d", size, i+1, shared, height)
			}
		}
	}
}

func TestParseKeepsOriginalPages(t *testing.T) {
	f := newFixture(t, answer{raw: document(t, map[string]any{"pages": []int{2, 3}}, map[string]any{"pages": []int{5}, "receipt_no": "0002", "merchant": "別の店"})})
	id, job := f.submit(t, owner, "shared", nil, upload{mimeJPEG, photo(t, 400, 3000, 1)}, jpegFile(t, 2))
	f.run(t, job)
	got := f.of(t, id)
	if len(f.model.calls[0].Pages) != 5 || len(got) != 2 || len(got[0].Pages) != 1 || got[0].Pages[0] != 1 || got[1].Pages[0] != 2 {
		t.Errorf("보낸 조각 %d개", len(f.model.calls[0].Pages))
	}
}

func TestPrepareImageRejects(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("GIF89a"), photo(t, 300, 300, 1)[:200]} {
		if _, err := prepareImage(t.Context(), data); !errors.Is(err, failImage) {
			t.Errorf("오류 %v", err)
		}
	}
}

func TestDifferenceHash(t *testing.T) {
	hash := func(width, height, seed int) uint64 {
		prepared, err := prepareImage(t.Context(), photo(t, width, height, seed))
		must(t, err)
		return prepared.hash
	}
	same := hash(300, 500, 1)
	if same != hash(300, 500, 1) {
		t.Error("같은 사진의 해시가 다릅니다")
	}
	if distance := bits.OnesCount64(same ^ hash(300, 500, 40)); distance < 10 {
		t.Errorf("다른 사진의 거리 %d", distance)
	}
}

func TestOrient(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 2, 1))
	source.Pix[0], source.Pix[4] = 1, 2 // 왼쪽 1, 오른쪽 2
	for orientation, want := range map[int][]uint8{1: {1, 2}, 2: {2, 1}, 3: {2, 1}, 4: {1, 2}, 5: {1, 2}, 6: {1, 2}, 7: {2, 1}, 8: {2, 1}} {
		got := orient(source, orientation)
		if got.Pix[0] != want[0] || got.Pix[4] != want[1] || (got.Rect.Dx() == 1) != (orientation >= 5) {
			t.Errorf("방향 %d: %d %d", orientation, got.Pix[0], got.Pix[4])
		}
	}
	for orientation := uint16(1); orientation <= 8; orientation++ {
		if got := exifOrientation(withEXIF(t, photo(t, 20, 20, 1), orientation), "jpeg"); got != int(orientation) {
			t.Errorf("읽은 방향 %d, 원하는 값 %d", got, orientation)
		}
	}
}
