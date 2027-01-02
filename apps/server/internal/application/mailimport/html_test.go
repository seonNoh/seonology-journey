package mailimport

import "testing"

func TestPlainText(t *testing.T) {
	for name, c := range map[string]struct{ source, want string }{
		"줄과 칸": {"<div>ご利用日<br>2027/01/02</div><table><tr><td>金額</td><td>1,200円</td></tr><tr><td>店舗</td><td>시험 상점</td></tr></table>",
			"ご利用日\n2027/01/02\n金額 1,200円\n店舗 시험 상점"},
		"보이지 않는 글자": {"<head><title>제목</title><style>p{color:red}</style></head><script>alert('<p>x</p>')</script><p>본문</p><noscript>x</noscript>", "본문"},
		"주소":        {`<p><a href="https://example.com/track?id=1">예약 확인</a><img src="https://example.com/a.png" alt="x"></p>`, "예약 확인"},
		"문자 참조":     {"<p>A&amp;B&nbsp;&nbsp;&yen;500</p>", "A&B \u00a5500"},
		"줄바꿈과 공백":   {"<p>여러\n  줄의   글</p>\n\n<p> </p>", "여러 줄의 글"},
		"닫지 않은 태그":  {"<div>앞<p>뒤", "앞\n뒤"},
		"글자만":       {"그냥 글자", "그냥 글자"},
		"빈 글":       {"", ""},
	} {
		if got := PlainText(c.source); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
