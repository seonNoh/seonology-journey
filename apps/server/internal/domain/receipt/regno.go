package receipt

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	jpRegNo = regexp.MustCompile(`T([0-9]{13})(?:[^0-9]|$)`)
	jpDigit = regexp.MustCompile(`^[0-9]{13}$`)
	krRegNo = regexp.MustCompile(`^[0-9]{10}$`)
)

// NormalizeRegNo는 인쇄된 등록번호에서 공백과 하이픈을 떼고 나라를 판별한다.
// 일본은 T와 13자리, 한국은 10자리로 돌려준다. 자릿수가 맞지 않으면 나라가 비어 있다.
func NormalizeRegNo(printed string) (regNo, country string) {
	regNo = strings.Map(func(char rune) rune {
		if char >= 0xFF01 && char <= 0xFF5E {
			char -= 0xFEE0 // 전각 영숫자와 기호
		}
		if unicode.IsSpace(char) || unicode.Is(unicode.Pd, char) || strings.ContainsRune("\u2212\u30fc\uff70", char) {
			return -1
		}
		return unicode.ToUpper(char)
	}, printed)

	if match := jpRegNo.FindStringSubmatch(regNo); match != nil {
		return "T" + match[1], "JP"
	}
	if jpDigit.MatchString(regNo) {
		return "T" + regNo, "JP"
	}
	if krRegNo.MatchString(regNo) {
		return regNo, "KR"
	}
	return regNo, ""
}

// VerifyJPCorporateNo는 법인번호 13자리의 검증 숫자를 확인한다. 앞의 T는 있어도 된다.
// 개인사업자의 등록번호는 규칙이 다를 수 있으므로, 거짓이어도 저장을 막지 않고 다시 읽을 칸으로만 표시한다.
func VerifyJPCorporateNo(regNo string) bool {
	regNo = strings.TrimPrefix(regNo, "T")
	if !jpDigit.MatchString(regNo) {
		return false
	}
	sum := 0
	for i := 1; i < len(regNo); i++ {
		// 오른쪽 끝 숫자부터 1과 2를 번갈아 곱한다.
		sum += int(regNo[i]-'0') * (1 + i%2)
	}
	return int(regNo[0]-'0') == 9-sum%9
}

// VerifyKRBusinessNo는 하이픈을 뗀 사업자등록번호 10자리의 검증 숫자를 확인한다.
func VerifyKRBusinessNo(regNo string) bool {
	if !krRegNo.MatchString(regNo) {
		return false
	}
	sum := int(regNo[8]-'0') * 5 / 10
	for i, weight := range []int{1, 3, 7, 1, 3, 7, 1, 3, 5} {
		sum += int(regNo[i]-'0') * weight
	}
	return (10-sum%10)%10 == int(regNo[9]-'0')
}
