package place

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
)

const minPhoneDigits = 8 // 한국의 대표번호 1588-0000

// NormalizePhone은 전화번호를 국가 번호가 붙은 숫자로 바꾼다. country는 JP, KR이고
// 국가 번호 없이 0으로 시작하는 번호에만 쓴다. 8자리보다 짧으면 빈 문자열이다.
func NormalizePhone(phone, country string) string {
	digits := phoneDigits(phone)
	code := map[string]string{"JP": "81", "KR": "82"}[country]
	switch {
	case strings.HasPrefix(digits, "810"), strings.HasPrefix(digits, "820"):
		digits = digits[:2] + digits[3:] // +81 (0)11-...
	case code != "" && strings.HasPrefix(digits, "0"):
		digits = code + digits[1:]
	}
	if len(digits) < minPhoneDigits {
		return ""
	}
	return digits
}

// PhoneKeys는 places.phone_norm과 비교할 값이다. phone_norm은 원본의 숫자만 남긴 값이어서
// 국가 번호가 없을 수도 있으므로 국가 번호를 붙인 값과 국내 번호를 모두 돌려준다.
func PhoneKeys(phone, country string) []string {
	normal := NormalizePhone(phone, country)
	if normal == "" {
		return nil
	}
	keys := []string{normal}
	if strings.HasPrefix(normal, "81") || strings.HasPrefix(normal, "82") {
		keys = append(keys, "0"+normal[2:])
	}
	return keys
}

func phoneDigits(phone string) string {
	return strings.Map(func(char rune) rune {
		if char = foldWidth(char); char < '0' || char > '9' {
			return -1
		}
		return char
	}, phone)
}

// companyForms는 이름을 비교할 때 지우는 회사 형태이다.
var companyForms = strings.NewReplacer(
	"株式会社", "", "有限会社", "", "合同会社", "", "(株)", "", "(有)", "", "㈱", "", "㈲", "",
	"주식회사", "", "유한회사", "", "(주)", "", "㈜", "",
)

// NormalizeName은 가게 이름을 비교용으로 바꾼다.
// 전각과 반각을 맞추고 회사 형태, 공백, 기호를 지운 뒤 소문자로 바꾼다. 「ー」는 글자이므로 남긴다.
func NormalizeName(name string) string {
	runes := make([]rune, 0, len(name))
	for _, char := range name {
		char = foldWidth(char)
		if n := len(runes); n > 0 {
			if joined, ok := voiced(runes[n-1], char); ok {
				runes[n-1] = joined
				continue
			}
		}
		runes = append(runes, char)
	}
	return strings.ToLower(strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) || unicode.IsPunct(char) || unicode.IsSymbol(char) {
			return -1
		}
		return char
	}, companyForms.Replace(string(runes))))
}

// halfKana는 U+FF61~U+FF9F에 대응하는 전각 글자이다.
var halfKana = []rune("。「」、・ヲァィゥェォャュョッーアイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワン\u3099\u309A")

func foldWidth(char rune) rune {
	switch {
	case char >= 0xFF01 && char <= 0xFF5E:
		return char - 0xFEE0
	case char >= 0xFF61 && char <= 0xFF9F:
		return halfKana[char-0xFF61]
	}
	return char
}

// voiced는 가나와 뒤따르는 탁점, 반탁점을 한 글자로 합친다.
func voiced(base, mark rune) (rune, bool) {
	if base >= 0x3041 && base <= 0x3096 { // 히라가나
		joined, ok := voiced(base+0x60, mark)
		return joined - 0x60, ok
	}
	switch {
	case mark == 0x3099 && base == 'ウ':
		return 'ヴ', true
	case mark == 0x3099 && strings.ContainsRune("カキクケコサシスセソタチツテトハヒフヘホ", base):
		return base + 1, true
	case mark == 0x309A && strings.ContainsRune("ハヒフヘホ", base):
		return base + 2, true
	}
	return 0, false
}

// NameSimilarity는 정규화한 두 이름의 트라이그램 유사도이고 0~1이다. 빈 이름은 0이다.
func NameSimilarity(a, b string) float64 {
	a, b = NormalizeName(a), NormalizeName(b)
	if a == "" || b == "" {
		return 0
	}
	left, right := trigrams(a), trigrams(b)
	common := 0
	for gram := range left {
		if _, ok := right[gram]; ok {
			common++
		}
	}
	return float64(common) / float64(len(left)+len(right)-common)
}

// trigrams는 pg_trgm처럼 앞에 공백 두 칸, 뒤에 한 칸을 붙여 세 글자씩 자른다.
func trigrams(text string) map[[3]rune]struct{} {
	runes := []rune("  " + text + " ")
	set := make(map[[3]rune]struct{}, len(runes))
	for i := range len(runes) - 2 {
		set[[3]rune(runes[i:i+3])] = struct{}{}
	}
	return set
}

// Lookup은 링크나 글에서 읽은 장소이다. 모르는 값은 비워 둔다.
type Lookup struct {
	Name          string
	Phone         string
	Country       string // JP, KR
	GooglePlaceID string
	Point         *Point
	AreaCode      string
}

// Candidate는 장소 자료에서 찾은 후보이다.
type Candidate struct {
	ID            string
	Names         []string // 원래 이름, 한국어와 일본어 이름, 별칭
	Phone         string
	Country       string
	GooglePlaceID string
	Point         Point
	AreaCode      string
}

const (
	nearbyNameMeters     = 150
	nearbyNameSimilarity = .4
	areaNameSimilarity   = .6
	maxCandidates        = 3
)

// matchRank는 후보를 찾은 방법이다. 값이 작을수록 먼저 쓴다.
type matchRank int

const (
	byPhone matchRank = iota
	byGooglePlaceID
	byNearbyName
	byAreaName
	noMatch
)

// FindCandidates는 전화번호, 장소 번호, 150m 안의 이름, 같은 시·군·구의 이름 순서로 찾는다.
// 먼저 맞은 방법의 후보만 이름이 비슷한 순서로 3곳까지 돌려준다.
// unique가 참이면 하나로 정해졌으므로 바로 저장할 수 있다.
func FindCandidates(lookup Lookup, candidates []Candidate) (found []Candidate, unique bool) {
	type scored struct {
		Candidate
		similarity float64
		meters     float64
	}
	best := noMatch
	var matched []scored
	for _, candidate := range candidates {
		item := scored{Candidate: candidate}
		for _, name := range candidate.Names {
			item.similarity = max(item.similarity, NameSimilarity(lookup.Name, name))
		}
		if lookup.Point != nil {
			item.meters = lookup.Point.MetersTo(candidate.Point)
		}
		rank := rankOf(lookup, candidate, item.similarity, item.meters)
		if rank == noMatch || rank > best {
			continue
		}
		if rank < best {
			best, matched = rank, matched[:0]
		}
		matched = append(matched, item)
	}
	slices.SortStableFunc(matched, func(a, b scored) int {
		return cmp.Or(cmp.Compare(b.similarity, a.similarity), cmp.Compare(a.meters, b.meters), cmp.Compare(a.ID, b.ID))
	})
	for _, item := range matched[:min(len(matched), maxCandidates)] {
		found = append(found, item.Candidate)
	}
	return found, len(matched) == 1
}

func rankOf(lookup Lookup, candidate Candidate, similarity, meters float64) matchRank {
	phone := NormalizePhone(lookup.Phone, lookup.Country)
	switch {
	case phone != "" && phone == NormalizePhone(candidate.Phone, cmp.Or(candidate.Country, lookup.Country)):
		return byPhone
	case lookup.GooglePlaceID != "" && lookup.GooglePlaceID == candidate.GooglePlaceID:
		return byGooglePlaceID
	case lookup.Point != nil && meters <= nearbyNameMeters && similarity >= nearbyNameSimilarity:
		return byNearbyName
	case lookup.AreaCode != "" && lookup.AreaCode == candidate.AreaCode && similarity >= areaNameSimilarity:
		return byAreaName
	}
	return noMatch
}

// SignalMeters 안에 있는 장소를 사진 묶음과 도착 알림의 후보로 본다.
const SignalMeters = 150

// SignalWeight는 사진 묶음이나 도착 알림의 중심에서 본 후보의 가중치이다. place_match.sql의 식과 같다.
// inUse는 전에 갔거나 찜한 장소이다. 150m 밖이면 0이다.
func SignalWeight(meters float64, category string, inUse bool) float64 {
	if meters > SignalMeters {
		return 0
	}
	return math.Exp(-meters/60) * categoryWeight(category, inUse)
}

func categoryWeight(category string, inUse bool) float64 {
	if inUse {
		return 1.3
	}
	switch category {
	case Restaurant, Cafe, Onsen, Attraction, Park, Viewpoint, Museum, ShrineTemple, AquariumZoo, Ski, Camp, Waterside:
		return 1
	case Bakery, Bar, Lodging, Activity, RoadStation:
		return .9
	case Shopping, Grocery:
		return .7
	case Station:
		return .5
	}
	return .3
}

// Zone은 방문을 기록하지 않는 구역이다.
type Zone struct {
	Center  Point
	RadiusM float64
}

// InZone은 좌표가 기록 제외 구역 안에 있는지 확인한다. 경계도 안으로 본다.
// 거리를 계산할 수 없는 좌표도 안으로 보아 기록하지 않는다.
func InZone(at Point, zones []Zone) bool {
	return slices.ContainsFunc(zones, func(zone Zone) bool {
		return !(at.MetersTo(zone.Center) > zone.RadiusM) // NaN이면 참이어야 한다
	})
}

// CanGeofence는 좌표로 휴대폰의 알림 구역을 만들 수 있는지 확인한다.
// Google과 카카오의 좌표는 약관 때문에 쓸 수 없고, 출처를 모르는 좌표도 쓰지 않는다.
//
// coordSource는 좌표의 출처(장소는 places.source), externalProvider는 카드의 외부 출처이다.
// 기존 카드에는 카카오에서 받은 좌표가 user로 적혀 있으므로 user이면 외부 출처도 확인한다.
func CanGeofence(coordSource, externalProvider string) bool {
	switch coordSource {
	case "overture", "osm", "tourapi", "road_station":
		return true
	case "user":
		provider := strings.ToLower(externalProvider)
		return !strings.HasPrefix(provider, "google") && !strings.HasPrefix(provider, "kakao")
	}
	return false
}
