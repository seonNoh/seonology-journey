package mailimport

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// PlainText는 메일의 HTML에서 화면에 보이는 글자만 꺼낸다. 그림과 링크의 주소는 버리고 어떤 주소도 열지 않는다.
// 줄을 바꾸는 태그마다 줄을 나누고 표의 칸은 공백으로 나눈다.
func PlainText(source string) string {
	tokens := html.NewTokenizer(strings.NewReader(source))
	var text strings.Builder
	var skipped atom.Atom // 이 태그가 닫힐 때까지 버린다
	for {
		kind := tokens.Next()
		switch kind {
		case html.ErrorToken: // 끝. 메모리에서 읽으므로 다른 오류는 없다
			return tidy(text.String())
		case html.TextToken:
			if skipped == 0 {
				text.WriteString(strings.NewReplacer("\r", " ", "\n", " ").Replace(string(tokens.Text())))
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			name, _ := tokens.TagName()
			tag := atom.Lookup(name)
			switch {
			case skipped != 0:
				if kind == html.EndTagToken && tag == skipped {
					skipped = 0
				}
			case kind == html.StartTagToken && hidden[tag]:
				skipped = tag
			case lineBreaks[tag]:
				text.WriteByte('\n')
			case tag == atom.Td || tag == atom.Th:
				text.WriteByte(' ')
			}
		}
	}
}

var hidden = map[atom.Atom]bool{atom.Script: true, atom.Style: true, atom.Title: true, atom.Template: true, atom.Noscript: true}

var lineBreaks = map[atom.Atom]bool{atom.Br: true, atom.P: true, atom.Div: true, atom.Tr: true, atom.Table: true, atom.Li: true, atom.Ul: true,
	atom.Ol: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Hr: true, atom.Section: true,
	atom.Article: true, atom.Header: true, atom.Footer: true, atom.Blockquote: true, atom.Pre: true, atom.Dt: true, atom.Dd: true}

// tidy는 이어진 공백을 하나로 줄이고 빈 줄을 뺀다.
func tidy(text string) string {
	var lines []string
	for line := range strings.Lines(text) {
		if words := strings.Fields(line); len(words) > 0 {
			lines = append(lines, strings.Join(words, " "))
		}
	}
	return strings.Join(lines, "\n")
}
