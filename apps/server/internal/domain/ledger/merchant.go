package ledger

import (
	"math/big"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// companySuffixes는 NFKC로 바꾼 이름에서 지운다. ㈜와 ㈱는 NFKC에서 (주)와 (株)가 된다.
var companySuffixes = strings.NewReplacer(
	"株式会社", "", "有限会社", "", "合同会社", "", "(株)", "", "(有)", "",
	"주식회사", "", "유한회사", "", "(주)", "",
)

// NormalizeMerchant는 가게와 품목 이름을 비교용으로 바꾼다.
// 회사 형태, 공백, 기호를 지우고 소문자로 바꾼다. 「ー」는 글자이므로 지우지 않는다.
func NormalizeMerchant(name string) string {
	name = companySuffixes.Replace(nfkc(name))
	return strings.ToLower(strings.Map(func(char rune) rune {
		if ignoredInName(char) {
			return -1
		}
		return char
	}, name))
}

// NamesCard는 은행 명세서의 이름이 카드 회사인지 확인한다. 반각으로 적은 명세서는 「ー」를 하이픈으로 쓰기도 한다.
func NamesCard(name string) bool {
	name = strings.ToLower(strings.Map(func(char rune) rune {
		switch {
		case unicode.IsSpace(char):
			return -1
		case char == '-' || char >= 0x2010 && char <= 0x2015 || char == 0x2212:
			return 'ー'
		}
		return char
	}, nfkc(name)))
	return strings.Contains(name, "カード") || strings.Contains(name, "카드") || strings.Contains(name, "card")
}

func ignoredInName(char rune) bool {
	return unicode.IsSpace(char) ||
		char >= 0x1C && char <= 0x1F || // 기준 구현의 \s에 들어 있는 구분 문자
		char >= 0x2010 && char <= 0x2015 || // 하이픈과 대시
		strings.ContainsRune("\u30fb\uff65.,'\"()-_/\u2212", char)
}

// trigrams는 PostgreSQL pg_trgm처럼 앞에 공백 두 칸, 뒤에 한 칸을 붙여 세 글자씩 자른다.
func trigrams(text string) map[[3]rune]struct{} {
	runes := []rune("  " + text + " ")
	set := make(map[[3]rune]struct{}, len(runes))
	for i := range len(runes) - 2 {
		set[[3]rune(runes[i:i+3])] = struct{}{}
	}
	return set
}

// Similarity는 정규화한 두 이름의 유사도이다. 0부터 1까지의 정확한 유리수이다.
// 둘 다 빈 이름이면 1이므로, 가게 이름이 없는 후보는 이 함수를 부르지 않고 MatchScore에 nil을 넘긴다.
func Similarity(a, b string) *big.Rat {
	left, right := trigrams(NormalizeMerchant(a)), trigrams(NormalizeMerchant(b))
	common := 0
	for gram := range left {
		if _, ok := right[gram]; ok {
			common++
		}
	}
	return big.NewRat(int64(common), int64(len(left)+len(right)-common))
}

// ItemSize는 품목 이름에 적힌 용량이다. Unit은 g, ml, ea 가운데 하나이다.
type ItemSize struct {
	Name  string // 용량을 뗀 이름
	Value *big.Rat
	Unit  string
}

var (
	sizePattern  = regexp.MustCompile(`(?i)([0-9]{1,3}(?:,[0-9]{3})+|[0-9]{1,6})(\.[0-9]{1,3})?\s*(kg|g|ml|l|個|개|ea)(?:入り|入|입)?`)
	countPattern = regexp.MustCompile(`(?i)^\s*[x×*]\s*([0-9]{1,3})(?:[^0-9]|$)`)

	sizeUnits = map[string]struct {
		unit  string
		scale int64
	}{
		"g": {"g", 1}, "kg": {"g", 1000}, "ml": {"ml", 1}, "l": {"ml", 1000},
		"個": {"ea", 1}, "개": {"ea", 1}, "ea": {"ea", 1},
	}
	maxSize = ratInt(999_999_999) // receipt_items.size_value numeric(12, 3)
)

// ExtractSize는 품목 이름에서 용량을 떼어 낸다. 「500ml×6」은 3000ml이다.
// 무게나 부피가 있으면 그 값을 쓰고, 없으면 개수를 쓴다.
func ExtractSize(name string) (ItemSize, bool) {
	name = nfkc(name)
	var found ItemSize
	for _, at := range sizePattern.FindAllStringSubmatchIndex(name, -1) {
		before, _ := utf8.DecodeLastRuneInString(name[:at[0]])
		if before >= '0' && before <= '9' || before == '.' || before == ',' {
			continue
		}
		end, count := at[1], int64(1)
		if times := countPattern.FindStringSubmatchIndex(name[end:]); times != nil {
			parsed, _ := new(big.Int).SetString(name[end+times[2]:end+times[3]], 10)
			count = parsed.Int64()
			end += times[3]
		} else if after, _ := utf8.DecodeRuneInString(name[end:]); after >= 'a' && after <= 'z' || after >= 'A' && after <= 'Z' {
			continue
		}

		digits := strings.ReplaceAll(name[at[2]:at[3]], ",", "")
		if at[4] >= 0 {
			digits += name[at[4]:at[5]]
		}
		value, ok := new(big.Rat).SetString(digits)
		unit := sizeUnits[strings.ToLower(name[at[6]:at[7]])]
		if !ok {
			continue
		}
		value.Mul(value, ratInt(unit.scale*count))
		if value.Sign() <= 0 || value.Cmp(maxSize) > 0 || found.Unit != "" && unit.unit == "ea" {
			continue
		}
		rest := strings.Join(strings.Fields(name[:at[0]]+" "+name[end:]), " ")
		found = ItemSize{Name: rest, Value: value, Unit: unit.unit}
		if unit.unit != "ea" {
			break
		}
	}
	return found, found.Unit != ""
}
