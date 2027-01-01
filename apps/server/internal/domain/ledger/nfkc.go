package ledger

import (
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

//go:generate sh -c "python3 nfkc_gen.py | gofmt > nfkc_table.go"

// 한글 음절의 분해와 합성은 유니코드 표준 3.12의 식을 쓴다.
const (
	hangulS, hangulL, hangulV, hangulT = 0xAC00, 0x1100, 0x1161, 0x11A7
	hangulLs, hangulVs, hangulTs       = 19, 21, 28
	hangulSs                           = hangulLs * hangulVs * hangulTs
)

type nfkcTables struct {
	decomposed map[rune]string
	composed   map[[2]rune]rune
	classes    map[rune]uint8
}

var loadNFKC = sync.OnceValue(func() nfkcTables {
	tables := nfkcTables{
		decomposed: make(map[rune]string),
		composed:   make(map[[2]rune]rune),
		classes:    make(map[rune]uint8),
	}
	for record := range strings.Lines(nfkcDecomposed) {
		char, size := utf8.DecodeRuneInString(record)
		tables.decomposed[char] = strings.TrimSuffix(record[size:], "\n")
	}
	for triple := range slices.Chunk([]rune(nfkcComposed), 3) {
		tables.composed[[2]rune{triple[0], triple[1]}] = triple[2]
	}
	for class, chars := range nfkcClasses {
		for _, char := range chars {
			tables.classes[char] = class
		}
	}
	return tables
})

// nfkc는 유니코드 정규화 NFKC이다. domain은 표준 라이브러리만 쓰므로 직접 구현한다.
func nfkc(text string) string {
	if isASCII(text) {
		return text
	}
	tables := loadNFKC()

	runes := make([]rune, 0, len(text))
	for _, char := range text {
		if index := char - hangulS; index >= 0 && index < hangulSs {
			runes = append(runes, hangulL+index/(hangulVs*hangulTs), hangulV+index%(hangulVs*hangulTs)/hangulTs)
			if tail := index % hangulTs; tail > 0 {
				runes = append(runes, hangulT+tail)
			}
		} else if parts, ok := tables.decomposed[char]; ok {
			runes = append(runes, []rune(parts)...)
		} else {
			runes = append(runes, char)
		}
	}

	for start := 0; start < len(runes); start++ {
		end := start
		for end < len(runes) && tables.classes[runes[end]] > 0 {
			end++
		}
		slices.SortStableFunc(runes[start:end], func(a, b rune) int {
			return int(tables.classes[a]) - int(tables.classes[b])
		})
		start = end
	}
	return string(tables.compose(runes))
}

func (tables nfkcTables) compose(runes []rune) []rune {
	out := runes[:0]
	starter := -1
	for _, char := range runes {
		class := tables.classes[char]
		// 바로 앞 결합 문자의 순서가 같거나 크면 시작 글자와 합칠 수 없다.
		blocked := starter >= 0 && len(out)-1 > starter && tables.classes[out[len(out)-1]] >= class
		if starter >= 0 && !blocked {
			if joined, ok := tables.join(out[starter], char); ok {
				out[starter] = joined
				continue
			}
		}
		if class == 0 {
			starter = len(out)
		}
		out = append(out, char)
	}
	return out
}

func (tables nfkcTables) join(a, b rune) (rune, bool) {
	if l, v := a-hangulL, b-hangulV; l >= 0 && l < hangulLs && v >= 0 && v < hangulVs {
		return hangulS + (l*hangulVs+v)*hangulTs, true
	}
	if s, t := a-hangulS, b-hangulT; s >= 0 && s < hangulSs && s%hangulTs == 0 && t > 0 && t < hangulTs {
		return a + t, true
	}
	joined, ok := tables.composed[[2]rune{a, b}]
	return joined, ok
}

func isASCII(text string) bool {
	for i := range len(text) {
		if text[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
