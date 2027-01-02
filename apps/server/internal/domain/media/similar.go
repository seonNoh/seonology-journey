package media

import (
	"image"
	"image/draw"
	"math"
	"math/bits"
	"time"
)

const (
	// SameShotBits와 SameShotGap 안이면 형식만 다른 같은 사진으로 본다.
	SameShotBits = 6
	SameShotGap  = 2 * time.Second

	hashWidth, hashHeight = 9, 8
)

// Gray는 해시와 선명도를 계산할 밝기 이미지이다. 사진끼리 비교하려면 모두 sm에서 만들어야 한다.
func Gray(source image.Image) *image.Gray {
	if gray, ok := source.(*image.Gray); ok {
		return gray
	}
	gray := image.NewGray(image.Rect(0, 0, source.Bounds().Dx(), source.Bounds().Dy()))
	draw.Draw(gray, gray.Bounds(), source, source.Bounds().Min, draw.Src)
	return gray
}

// DHash는 9×8칸으로 줄인 밝기에서 오른쪽 칸이 더 밝으면 1인 64비트이다. 왼쪽 위가 가장 높은 비트이다.
func DHash(gray *image.Gray) uint64 {
	var hash uint64
	for y := range hashHeight {
		left := cellBrightness(gray, 0, y)
		for x := 1; x < hashWidth; x++ {
			right := cellBrightness(gray, x, y)
			hash <<= 1
			if right > left {
				hash |= 1
			}
			left = right
		}
	}
	return hash
}

// cellBrightness는 칸에 든 화소의 평균 밝기이다. 사진이 칸보다 작으면 가장 가까운 화소를 쓴다.
func cellBrightness(gray *image.Gray, x, y int) float64 {
	width, height := gray.Bounds().Dx(), gray.Bounds().Dy()
	if width == 0 || height == 0 {
		return 0
	}
	left, top := x*width/hashWidth, y*height/hashHeight
	right, bottom := max((x+1)*width/hashWidth, left+1), max((y+1)*height/hashHeight, top+1)
	sum := 0
	for row := top; row < bottom; row++ {
		for _, value := range gray.Pix[row*gray.Stride+left : row*gray.Stride+right] {
			sum += int(value)
		}
	}
	return float64(sum) / float64((right-left)*(bottom-top))
}

// HashDistance는 두 해시에서 서로 다른 비트의 수이다.
func HashDistance(a, b uint64) int { return bits.OnesCount64(a ^ b) }

// SameShot은 형식만 다른 같은 사진인지 확인한다.
func SameShot(hashA, hashB uint64, takenA, takenB time.Time) bool {
	return takenA.Sub(takenB).Abs() <= SameShotGap && HashDistance(hashA, hashB) <= SameShotBits
}

// Sharpness는 라플라시안의 분산이다. 윤곽이 또렷할수록 크고, 흔들리거나 초점이 나간 사진은 작다.
func Sharpness(gray *image.Gray) float64 {
	width, height := gray.Bounds().Dx(), gray.Bounds().Dy()
	if width < 3 || height < 3 {
		return 0
	}
	var sum, squares float64
	for y := 1; y < height-1; y++ {
		above, row, below := gray.Pix[(y-1)*gray.Stride:], gray.Pix[y*gray.Stride:], gray.Pix[(y+1)*gray.Stride:]
		for x := 1; x < width-1; x++ {
			value := float64(4*int(row[x]) - int(row[x-1]) - int(row[x+1]) - int(above[x]) - int(below[x]))
			sum += value
			squares += value * value
		}
	}
	count := float64((width - 2) * (height - 2))
	mean := sum / count
	return squares/count - mean*mean
}

// CosineDistance는 0이면 같은 방향, 2이면 반대 방향이다. 길이가 다르거나 0인 벡터는 비교할 수 없으므로 2이다.
func CosineDistance(a, b []float32) float64 {
	if len(a) != len(b) {
		return 2
	}
	var dot, normA, normB float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot, normA, normB = dot+x*y, normA+x*x, normB+y*y
	}
	if normA == 0 || normB == 0 {
		return 2
	}
	return 1 - dot/math.Sqrt(normA*normB)
}
