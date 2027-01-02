package media

import (
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

func paint(width, height int, at func(x, y float64) float64) *image.Gray {
	gray := image.NewGray(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			gray.SetGray(x, y, color.Gray{Y: uint8(255 * at(float64(x)/float64(width), float64(y)/float64(height)))})
		}
	}
	return gray
}

func waves(x, y float64) float64 { return .5 + .25*math.Sin(9*x+4*y) + .25*math.Cos(7*y-3*x) }

func TestDHash(t *testing.T) {
	photo := DHash(paint(512, 384, waves))
	if distance := HashDistance(photo, DHash(paint(300, 225, waves))); distance > 2 {
		t.Errorf("크기만 다른 사진의 차이 %d", distance)
	}
	other := DHash(paint(512, 384, func(x, y float64) float64 { return waves(1-x, y) }))
	if distance := HashDistance(photo, other); distance <= SameShotBits {
		t.Errorf("뒤집은 사진의 차이 %d", distance)
	}
	if got := DHash(paint(90, 80, func(x, _ float64) float64 { return x })); got != math.MaxUint64 {
		t.Errorf("오른쪽이 밝은 사진 %x", got)
	}
	for _, size := range []image.Point{{}, {1, 1}, {3, 500}} {
		_ = DHash(image.NewGray(image.Rectangle{Max: size}))
	}
	at := time.Now()
	if !SameShot(0, 0b111111, at, at.Add(-2*time.Second)) || SameShot(0, 0b1111111, at, at) || SameShot(0, 0, at, at.Add(2001*time.Millisecond)) {
		t.Error("같은 사진의 경계")
	}
}

func TestSharpness(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	sharp := paint(128, 96, func(_, _ float64) float64 { return random.Float64() })
	blurred := image.NewGray(sharp.Bounds())
	for y := 1; y < 95; y++ {
		for x := 1; x < 127; x++ {
			sum := 0
			for _, offset := range []image.Point{{-1, 0}, {1, 0}, {0, -1}, {0, 1}, {0, 0}} {
				sum += int(sharp.GrayAt(x+offset.X, y+offset.Y).Y)
			}
			blurred.SetGray(x, y, color.Gray{Y: uint8(sum / 5)})
		}
	}
	if clear, soft := Sharpness(sharp), Sharpness(blurred); clear <= soft*2 || soft <= 0 {
		t.Errorf("선명도 %f, 흐린 사진 %f", clear, soft)
	}
	if flat := Sharpness(paint(64, 64, func(_, _ float64) float64 { return .5 })); flat != 0 {
		t.Errorf("무늬 없는 사진 %f", flat)
	}
	// 가운데 한 점만 밝은 3×3 사진은 값이 하나이므로 분산이 0이다.
	if got := Sharpness(image.NewGray(image.Rect(0, 0, 2, 2))); got != 0 {
		t.Errorf("작은 사진 %f", got)
	}
}

func TestGray(t *testing.T) {
	source := image.NewNRGBA(image.Rect(10, 10, 14, 13))
	source.Set(10, 10, color.White)
	gray := Gray(source)
	if gray.Bounds() != image.Rect(0, 0, 4, 3) || gray.GrayAt(0, 0).Y != 255 || gray.GrayAt(1, 0).Y != 0 {
		t.Errorf("밝기 이미지 %v %v", gray.Bounds(), gray.Pix)
	}
	part := gray.SubImage(image.Rect(1, 1, 4, 3)).(*image.Gray)
	if DHash(part) != 0 || Sharpness(part) != 0 {
		t.Error("잘라 낸 이미지")
	}
}

func TestCosineDistance(t *testing.T) {
	for _, tc := range []struct {
		a, b []float32
		want float64
	}{
		{[]float32{1, 2}, []float32{2, 4}, 0}, {[]float32{1, 0}, []float32{0, 1}, 1}, {[]float32{1, 0}, []float32{-1, 0}, 2},
		{nil, nil, 2}, {[]float32{1}, []float32{1, 2}, 2}, {[]float32{0, 0}, []float32{1, 2}, 2},
	} {
		if got := CosineDistance(tc.a, tc.b); math.Abs(got-tc.want) > 1e-6 {
			t.Errorf("%v %v: %f", tc.a, tc.b, got)
		}
	}
}

// turned는 기준 벡터와의 코사인 거리가 distance인 벡터이다.
func turned(distance float64) []float32 {
	angle := math.Acos(1 - distance)
	return []float32{float32(math.Cos(angle)), float32(math.Sin(angle))}
}

func number(v float64) *float64 { return &v }

func TestBursts(t *testing.T) {
	start := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
	tower := &Point{35.6586, 139.7454}
	north := func(meters float64) *Point { return &Point{tower.Lat + meters/111195, tower.Lng} }
	at := func(id string, seconds float64, change ...func(*BurstPhoto)) BurstPhoto {
		photo := BurstPhoto{ID: id, TakenAt: start.Add(time.Duration(seconds * float64(time.Second))), Location: tower, Embedding: turned(0)}
		for _, apply := range change {
			apply(&photo)
		}
		return photo
	}
	place := func(p *Point) func(*BurstPhoto) { return func(b *BurstPhoto) { b.Location = p } }
	looks := func(v []float32) func(*BurstPhoto) { return func(b *BurstPhoto) { b.Embedding = v } }
	for name, tc := range map[string]struct {
		photos []BurstPhoto
		want   [][]string
	}{
		"single":                {[]BurstPhoto{at("a", 0)}, nil},
		"15 seconds":            {[]BurstPhoto{at("a", 0), at("b", 15)}, [][]string{{"a", "b"}}},
		"over 15 seconds":       {[]BurstPhoto{at("a", 0), at("b", 15.001)}, nil},
		"unsorted":              {[]BurstPhoto{at("b", 5), at("a", 0)}, [][]string{{"a", "b"}}},
		"29 meters":             {[]BurstPhoto{at("a", 0), at("b", 1, place(north(29)))}, [][]string{{"a", "b"}}},
		"31 meters":             {[]BurstPhoto{at("a", 0), at("b", 1, place(north(31)))}, nil},
		"one without location":  {[]BurstPhoto{at("a", 0), at("b", 1, place(nil))}, [][]string{{"a", "b"}}},
		"similar":               {[]BurstPhoto{at("a", 0), at("b", 1, looks(turned(.0599)))}, [][]string{{"a", "b"}}},
		"different":             {[]BurstPhoto{at("a", 0), at("b", 1, looks(turned(.061)))}, nil},
		"no embedding":          {[]BurstPhoto{at("a", 0), at("b", 1, looks(nil))}, nil},
		"60 seconds":            {[]BurstPhoto{at("a", 0), at("b", 15), at("c", 30), at("d", 45), at("e", 60), at("f", 61), at("g", 62)}, [][]string{{"a", "b", "c", "d", "e"}, {"f", "g"}}},
		"two people interleave": {[]BurstPhoto{at("a", 0), at("x", 1, looks(turned(1))), at("b", 2), at("y", 3, looks(turned(1)))}, [][]string{{"a", "b"}, {"x", "y"}}},
	} {
		var got [][]string
		for _, burst := range Bursts(tc.photos) {
			got = append(got, burst.PhotoIDs)
		}
		if !slices.EqualFunc(got, tc.want, slices.Equal[[]string]) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestBurstPrimary(t *testing.T) {
	type score struct{ sharp, ai, face *float64 }
	group := func(scores []score, change ...func([]BurstPhoto)) Burst {
		photos := make([]BurstPhoto, len(scores))
		for i, s := range scores {
			photos[i] = BurstPhoto{ID: string(rune('a' + i)), TakenAt: time.Unix(int64(i), 0), Embedding: turned(0), Sharpness: s.sharp, AIScore: s.ai, FaceScore: s.face}
		}
		for _, apply := range change {
			apply(photos)
		}
		bursts := Bursts(photos)
		if len(bursts) != 1 {
			t.Fatalf("묶음 %d개", len(bursts))
		}
		return bursts[0]
	}
	n := number
	// 선명도 순위는 a 0, b 0.5, c 1이다.
	base := []score{{n(10), n(.9), n(1)}, {n(20), n(.9), n(1)}, {n(30), n(.5), n(0)}}
	if got := group(base); got.PrimaryID != "b" || !slices.Equal(got.KeepIDs, []string{"b"}) { // .47 / .72 / .65
		t.Errorf("얼굴 포함 %+v", got)
	}
	noFace := slices.Clone(base)
	noFace[0].face = nil
	if got := group(noFace); got.PrimaryID != "c" { // .27 / .52 / .65
		t.Errorf("얼굴 값 누락 %+v", got)
	}
	if got := group([]score{{}, {}, {}}); got.PrimaryID != "a" {
		t.Errorf("점수 없음 %+v", got)
	}
	if got := group([]score{{}, {n(1), nil, nil}}); got.PrimaryID != "b" {
		t.Errorf("선명도를 아는 사진 %+v", got)
	}
	got := group(base, func(p []BurstPhoto) { p[0].Locked, p[2].Favorite = true, true })
	if got.PrimaryID != "a" || !slices.Equal(got.KeepIDs, []string{"a", "c"}) {
		t.Errorf("사용자가 고른 대표 %+v", got)
	}
	if got := group(base, func(p []BurstPhoto) { p[0].Favorite = true }); got.PrimaryID != "a" || len(got.KeepIDs) != 1 {
		t.Errorf("즐겨찾기 %+v", got)
	}
}

func TestDownloadName(t *testing.T) {
	tokyo, ok := Zone("Asia/Tokyo")
	if !ok {
		t.Fatal("시간대")
	}
	at := time.Date(2026, 11, 29, 20, 2, 3, 0, time.UTC)
	for original, want := range map[string]string{
		"IMG_0001.HEIC":        "20261130_050203_IMG_0001.HEIC",
		"눈 덮인 강.jpg":           "20261130_050203_눈 덮인 강.jpg",
		"../../etc/pass\x00wd": "20261130_050203_etcpasswd.heic",
		`C:\사진\a.jpg`:          "20261130_050203_C사진a.jpg",
		"invoice\u202egpj.exe": "20261130_050203_invoicegpj.exe",
		"사진 1.5배":              "20261130_050203_사진 1.5배.heic",
		"v1.2":                 "20261130_050203_v1.2.heic",
		"":                     "20261130_050203_photo.heic",
		"...":                  "20261130_050203_photo.heic",
		".jpg":                 "20261130_050203_jpg.heic",
		"\xff\xfe.jpg":         "20261130_050203_jpg.heic",
	} {
		if got := DownloadName(original, at, tokyo, HEIC); got != want {
			t.Errorf("%q: %q, 기대 %q", original, got, want)
		}
	}
	long := DownloadName(string(slices.Repeat([]rune{'강'}, 200))+".jpeg", at, tokyo, JPEG)
	if len(long) > maxNameBytes || len(long) < maxNameBytes-3 || long[len(long)-8:] != "강.jpeg" {
		t.Errorf("긴 이름 %d바이트 %q", len(long), long)
	}
	names := Names{}
	for _, want := range []string{"a.jpg", "a_2.jpg", "a_3.jpg"} {
		if got := names.Unique("a.jpg"); got != want {
			t.Errorf("%q, 기대 %q", got, want)
		}
	}
	if got := names.Unique("A.JPG"); got != "A_4.JPG" {
		t.Errorf("대소문자 %q", got)
	}
}

func TestZone(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for name, want := range map[string]int{"Asia/Seoul": 9 * 3600, "+09:00": 9 * 3600, "-03:30": -12600, "UTC": 0} {
		zone, ok := Zone(name)
		if !ok {
			t.Errorf("%s 읽기 실패", name)
			continue
		}
		if _, seconds := at.In(zone).Zone(); seconds != want {
			t.Errorf("%s: %d초", name, seconds)
		}
	}
	for _, name := range []string{"", "Local", "Nowhere/City", "../etc/passwd", "0900"} {
		if _, ok := Zone(name); ok {
			t.Errorf("%q를 받음", name)
		}
	}
}
