// 명세서의 인코딩과 형식을 찾고 줄을 결제로 바꾼다.

package ledger

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/unicode/norm"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/secret"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
)

const (
	maxImportLines    = 5000
	importSampleLines = 10
	importHeaderLines = 10 // 머리글은 앞의 몇 줄 안에서만 찾는다
	maxImportColumns  = 200
	maxImportSpec     = 64 << 10
)

const (
	encodingUTF8    = "utf-8"
	encodingUTF8BOM = "utf-8-bom"
	encodingCP932   = "cp932"
	encodingCP949   = "cp949"
)

// 줄의 message로 보내는 코드이다. 문구는 화면이 정한다.
const (
	importMalformed   = "malformed_row"      // 따옴표가 맞지 않는다. 닫히지 않은 따옴표이면 그 뒤의 줄도 읽지 못했다
	importBadDate     = "bad_date"           // 날짜 형식이 다르다
	importTooWide     = "too_many_columns"   // 열 수가 머리글보다 많다
	importBadAmount   = "bad_amount"         // 금액을 읽을 수 없다
	importNoAmount    = "no_amount"          // 금액이 비어 있다
	importBothAmounts = "both_amounts"       // 출금과 입금이 모두 있다
	importBadCurrency = "bad_currency"       // 저장할 수 없는 통화이다
	importIDConflict  = "conflicting_id"     // 같은 거래 번호인데 내용이 다르다
	importNoDate      = "no_date"            // 날짜가 없는 줄이다
	importExcluded    = "excluded_by_source" // 원래 가계부에서 집계에 넣지 않은 줄이다
	importZero        = "zero_amount"        // 금액이 0이다
	importRepeated    = "repeated_row"       // 이 파일의 앞줄과 같다
)

var (
	importRoles = []string{"date", "out", "in", "signed", "transfer_amount", "foreign_out", "foreign_currency", "rate", "country", "kind",
		"merchant", "method", "installment", "installment_no", "user", "external_id", "fee", "billed", "note", "balance", "include", "account",
		"category", "subcategory", "transfer", "from", "to", "item", "currency", "original"}
	importAmountRoles = []string{"out", "in", "signed", "transfer_amount", "balance", "fee", "billed"}
	importEncodings   = []string{encodingUTF8, encodingUTF8BOM, encodingCP932, encodingCP949}
	importDateFormats = []string{"2006/1/2", "2006-1-2", "2006.1.2", "20060102", "2006年1月2日", "2006/1/2 15:04:05", "2006/1/2 15:04",
		"2006-1-2 15:04:05", "2006-1-2 15:04"}
	// importProbe는 날짜 형식에 연, 월, 일이 모두 있는지 확인하는 날짜이다.
	importProbe  = time.Date(2027, 11, 23, 0, 0, 0, 0, time.UTC)
	importNumber = regexp.MustCompile(`^([0-9]{1,15})(?:\.([0-9]{1,6}))?$`)
	importRate   = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,18})?$`)
	importSymbol = strings.NewReplacer(",", "", " ", "", "¥", "", `\`, "", "₩", "", "円", "", "원", "", "−", "-", "▲", "-", "△", "-")
)

// importColumn은 열을 머리글이나 0부터 세는 번호로 가리킨다.
type importColumn struct {
	Name  string
	Index int // Name이 비어 있을 때만 쓴다
}

func (c *importColumn) UnmarshalJSON(raw []byte) error {
	*c = importColumn{}
	if json.Unmarshal(raw, &c.Name) == nil {
		if importCell(c.Name) == "" {
			return invalid("열 이름")
		}
		return nil
	}
	if json.Unmarshal(raw, &c.Index) != nil || c.Index < 0 || c.Index >= maxImportColumns {
		return invalid("열 번호")
	}
	return nil
}

func (c importColumn) MarshalJSON() ([]byte, error) {
	if c.Name != "" {
		return json.Marshal(c.Name)
	}
	return json.Marshal(c.Index)
}

// importSpec은 import_profiles.spec이다.
type importSpec struct {
	Encodings           []string                `json:"encodings,omitempty"`
	Header              bool                    `json:"header"`
	DateFormats         []string                `json:"date_formats,omitempty"`
	Columns             map[string]importColumn `json:"columns"`
	SkipRowsWithoutDate bool                    `json:"skip_rows_without_date,omitempty"`
	ExcludeWhen         map[string]string       `json:"exclude_when,omitempty"`
	TransferWhen        map[string]string       `json:"transfer_when,omitempty"`
	Dedup               []string                `json:"dedup,omitempty"`
}

func parseImportSpec(raw json.RawMessage) (importSpec, error) {
	var spec importSpec
	if len(raw) > maxImportSpec {
		return spec, invalid("명세서 형식의 크기")
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return spec, invalid("명세서 형식")
	}
	for role, column := range spec.Columns {
		if !slices.Contains(importRoles, role) {
			return spec, invalid("열의 뜻")
		}
		if column.Name != "" && !spec.Header {
			return spec, invalid("머리글이 없는 파일의 열 번호")
		}
	}
	has := func(role string) bool { _, ok := spec.Columns[role]; return ok }
	if !has("date") || !slices.ContainsFunc([]string{"out", "in", "signed", "transfer_amount"}, has) {
		return spec, invalid("날짜와 금액의 열")
	}
	if has("signed") && (has("out") || has("in")) {
		return spec, invalid("금액의 열")
	}
	for _, name := range spec.Encodings {
		if !slices.Contains(importEncodings, name) {
			return spec, invalid("인코딩")
		}
	}
	for _, layout := range spec.DateFormats {
		at, err := time.Parse(layout, importProbe.Format(layout))
		if len(layout) > 40 || err != nil || at.Format(time.DateOnly) != importProbe.Format(time.DateOnly) {
			return spec, invalid("날짜 형식")
		}
	}
	for _, field := range spec.Dedup {
		if field != "account" && field != "ordinal" && !has(field) {
			return spec, invalid("중복을 찾는 열")
		}
	}
	return spec, nil
}

// dedup은 중복 키에 넣을 열과 순번을 쓰는지이다. 거래 번호가 없는 줄에는 byID를 끄고 부른다.
func (s importSpec) dedup(byID bool) (fields []string, ordinal bool) {
	_, mapped := s.Columns["external_id"]
	if byID && mapped && (len(s.Dedup) == 0 || slices.Contains(s.Dedup, "external_id")) {
		return []string{"external_id"}, false
	}
	for _, field := range s.Dedup {
		if field != "account" && field != "ordinal" && field != "external_id" {
			fields = append(fields, field)
		}
	}
	if len(fields) == 0 {
		for _, field := range []string{"date", "merchant", "item", "out", "in", "signed", "transfer_amount"} {
			if _, ok := s.Columns[field]; ok {
				fields = append(fields, field)
			}
		}
	}
	// 잔액이 있으면 같은 줄이 두 번 나오지 않는다. 없으면 같은 날 같은 결제가 사라지지 않게 순번을 붙인다.
	return fields, !slices.Contains(fields, "balance")
}

// importText는 한 인코딩으로 읽은 파일이다.
type importText struct {
	encoding string
	records  []importRecord
}

type importRecord struct {
	line   int
	cells  []string
	broken bool
}

// decodeImport는 파일을 읽을 수 있는 인코딩이다. CP932와 CP949는 같은 바이트를 모두 읽을 수 있어 둘 다 반환하고,
// 형식의 머리글이 맞는 쪽을 고른다. 첫 값은 글자의 종류로 짐작한 인코딩이다.
func decodeImport(data []byte) ([]importText, error) {
	if len(data) > MaxImportBytes || importLines(data) > maxImportLines {
		return nil, ErrTooLarge
	}
	if len(bytes.TrimSpace(data)) == 0 || bytes.IndexByte(data, 0) >= 0 {
		return nil, invalid("명세서 파일")
	}
	if text, ok := importDecode(data, encodingUTF8BOM); ok {
		return []importText{{encodingUTF8BOM, readImport(text)}}, nil
	}
	if text, ok := importDecode(data, encodingUTF8); ok {
		return []importText{{encodingUTF8, readImport(text)}}, nil
	}
	var found []importText
	for _, name := range []string{encodingCP932, encodingCP949} {
		if text, ok := importDecode(data, name); ok {
			found = append(found, importText{name, readImport(text)})
			if name == encodingCP949 && len(found) == 2 && looksKorean(data) {
				slices.Reverse(found)
			}
		}
	}
	if len(found) == 0 {
		return nil, invalid("명세서의 인코딩")
	}
	return found, nil
}

func importLines(data []byte) int {
	lines := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		lines++
	}
	return lines
}

func importDecode(data []byte, name string) (string, bool) {
	var table encoding.Encoding
	switch name {
	case encodingUTF8BOM:
		rest, ok := bytes.CutPrefix(data, []byte("\uFEFF"))
		return string(rest), ok && utf8.Valid(rest)
	case encodingUTF8:
		return string(data), utf8.Valid(data)
	case encodingCP932:
		table = japanese.ShiftJIS
	case encodingCP949:
		table = korean.EUCKR
	default:
		return "", false
	}
	text, err := table.NewDecoder().Bytes(data)
	return string(text), err == nil && !bytes.ContainsRune(text, utf8.RuneError)
}

// looksKorean은 한글 완성형의 글자가 일본어 글자보다 많은지이다. 한글 완성형의 첫 바이트는 CP932에서 반각 가타카나이다.
func looksKorean(data []byte) bool {
	hangul, other := 0, 0
	for i := 0; i+1 < len(data); i++ {
		if data[i] < 0x80 {
			continue
		}
		if data[i] >= 0xB0 && data[i] <= 0xC8 && data[i+1] >= 0xA1 {
			hangul++
		} else {
			other++
		}
		i++
	}
	return hangul > other
}

// readImport는 읽지 못한 줄을 표시하고 다음 줄을 계속 읽는다.
func readImport(text string) []importRecord {
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	var records []importRecord
	for {
		cells, err := reader.Read()
		var broken *csv.ParseError
		switch {
		case errors.Is(err, io.EOF):
			return records
		case errors.As(err, &broken):
			records = append(records, importRecord{line: broken.StartLine, cells: cells, broken: true})
		case err != nil: // 문자열을 읽으므로 다른 오류는 없다.
			return records
		case slices.ContainsFunc(cells, func(cell string) bool { return strings.TrimSpace(cell) != "" }):
			line, _ := reader.FieldPos(0)
			records = append(records, importRecord{line: line, cells: cells})
		}
	}
}

// importCell은 전각과 반각을 맞추고 앞뒤 공백을 뗀 값이다.
func importCell(value string) string { return strings.TrimSpace(norm.NFKC.String(value)) }

func importHeading(value string) string {
	return strings.Join(strings.Fields(norm.NFKC.String(value)), "")
}

// importLayout은 파일에 맞춘 형식이다.
type importLayout struct {
	spec    importSpec
	columns []string // 머리글. 없는 형식이면 nil
	roles   map[string]int
	exclude map[int]string
	move    map[int]string
	width   int
	rows    []importRecord
}

// fit은 파일의 머리글이 형식과 맞는지 확인한다. 머리글이 없는 형식은 날짜와 금액의 위치를 확인한다.
func (s importSpec) fit(text importText) (importLayout, bool) {
	if !s.Header {
		layout, ok := s.place(nil)
		layout.rows, layout.width = text.records, s.commonWidth(text.records)
		return layout, ok
	}
	for i, record := range text.records[:min(importHeaderLines, len(text.records))] {
		if record.broken {
			continue
		}
		if layout, ok := s.place(record.cells); ok {
			layout.columns, layout.width, layout.rows = record.cells, len(record.cells), text.records[i+1:]
			return layout, true
		}
	}
	return importLayout{}, false
}

func (s importSpec) place(header []string) (importLayout, bool) {
	layout := importLayout{spec: s, roles: map[string]int{}, exclude: map[int]string{}, move: map[int]string{}}
	index := make(map[string]int, len(header))
	for i, name := range header {
		if name = importHeading(name); name != "" {
			if _, ok := index[name]; !ok {
				index[name] = i
			}
		}
	}
	for role, column := range s.Columns {
		at := column.Index
		if column.Name != "" {
			found, ok := index[importHeading(column.Name)]
			if !ok {
				return layout, false
			}
			at = found
		} else if s.Header && at >= len(header) {
			return layout, false
		}
		layout.roles[role] = at
	}
	return layout, s.conditions(index, s.ExcludeWhen, layout.exclude) && s.conditions(index, s.TransferWhen, layout.move)
}

// conditions는 조건의 열 이름을 번호로 바꾼다. 머리글이 없으면 이름 자리에 번호를 적는다.
func (s importSpec) conditions(index map[string]int, from map[string]string, to map[int]string) bool {
	for name, value := range from {
		at, ok := index[importHeading(name)]
		if !s.Header {
			number, err := strconv.Atoi(name)
			at, ok = number, err == nil && number >= 0
		}
		if !ok {
			return false
		}
		to[at] = importCell(value)
	}
	return true
}

// commonWidth는 날짜가 있는 줄의 가장 흔한 열 수이다. 머리글이 없는 파일에서 열이 밀린 줄을 찾는 데 쓴다.
func (s importSpec) commonWidth(records []importRecord) int {
	counts := map[int]int{}
	for _, record := range records {
		if _, ok := s.dated(record); ok {
			counts[len(record.cells)]++
		}
	}
	width := 0
	for _, size := range slices.Sorted(maps.Keys(counts)) {
		if counts[size] > counts[width] {
			width = size
		}
	}
	for _, column := range s.Columns {
		width = max(width, column.Index+1)
	}
	return width
}

// dated는 머리글이 없는 형식에서 날짜가 있는 줄의 날짜이다.
func (s importSpec) dated(record importRecord) (time.Time, bool) {
	at := s.Columns["date"].Index
	if record.broken || at >= len(record.cells) {
		return time.Time{}, false
	}
	day, _, ok := s.date(importCell(record.cells[at]))
	return day, ok
}

// plausible은 형식을 지정하지 않은 파일을 머리글이 없는 형식으로 읽어도 되는지이다.
// 날짜가 있는 줄의 절반보다 많은 줄에서 금액을 읽어야 하고, 첫 줄 바로 앞에 머리글로 보이는 줄이 없어야 한다.
func (s importSpec) plausible(text importText) bool {
	dated, priced := 0, 0
	for i, record := range text.records {
		if _, ok := s.dated(record); !ok {
			continue
		}
		if dated == 0 && i > 0 && len(text.records[i-1].cells) >= len(record.cells) {
			return false
		}
		dated++
		for _, role := range []string{"out", "in", "signed"} {
			column, ok := s.Columns[role]
			if !ok || column.Index >= len(record.cells) {
				continue
			}
			if _, found, err := importAmount(record.cells[column.Index], money.BaseCurrency); found && err == nil {
				priced++
				break
			}
		}
	}
	return priced*2 > dated
}

// accepts는 형식이 그 인코딩을 쓰는지이다. UTF-8은 잘못 읽을 수 없으므로 머리글만 맞으면 받는다.
func (s importSpec) accepts(name string) bool {
	return len(s.Encodings) == 0 || name == encodingUTF8 || name == encodingUTF8BOM || slices.Contains(s.Encodings, name)
}

// importMatch는 파일과 맞는 형식이다.
type importMatch struct {
	encoding string
	profile  *ImportProfile // 열을 직접 지정했으면 nil
	layout   importLayout
}

// matchImport는 정해진 형식이 파일과 맞는 인코딩을 찾는다.
func matchImport(texts []importText, spec importSpec) (importMatch, bool) {
	for _, text := range texts {
		if !spec.accepts(text.encoding) {
			continue
		}
		if layout, ok := spec.fit(text); ok {
			return importMatch{encoding: text.encoding, layout: layout}, true
		}
	}
	return importMatch{}, false
}

// detectImport는 저장한 형식에서 파일과 맞는 것을 찾는다. 여러 개가 맞으면 열을 가장 많이 아는 형식을 쓴다.
// 머리글이 없는 형식은 근거가 약하므로 머리글이 맞는 형식이 없을 때만 본다.
func detectImport(texts []importText, profiles []ImportProfile) (importMatch, bool) {
	var best importMatch
	for _, header := range []bool{true, false} {
		for i := range profiles {
			spec, err := parseImportSpec(profiles[i].Spec)
			if err != nil || spec.Header != header {
				continue // 읽을 수 없는 형식 하나 때문에 다른 파일까지 막지 않는다.
			}
			for _, text := range texts {
				if !spec.accepts(text.encoding) || !header && (!slices.Contains(spec.Encodings, text.encoding) || !spec.plausible(text)) {
					continue
				}
				layout, ok := spec.fit(text)
				if ok && (best.profile == nil || len(layout.roles) > len(best.layout.roles)) {
					best = importMatch{encoding: text.encoding, profile: &profiles[i], layout: layout}
				}
				if ok {
					break
				}
			}
		}
		if best.profile != nil {
			return best, true
		}
	}
	return best, false
}

// importOutline은 형식을 모르는 파일에서 열을 고를 때 보여 줄 머리글이다. 열이 가장 많은 첫 줄이다.
func importOutline(records []importRecord) []string {
	var widest []string
	for _, record := range records {
		if len(record.cells) > len(widest) {
			widest = record.cells
		}
	}
	return widest
}

func importSample(records []importRecord) [][]string {
	sample := make([][]string, 0, importSampleLines)
	for _, record := range records[:min(importSampleLines, len(records))] {
		sample = append(sample, append([]string{}, record.cells...))
	}
	return sample
}

// importLine은 명세서의 한 줄이다. capture가 nil이면 저장할 수 없는 줄이고 status와 code가 이유이다.
type importLine struct {
	line    int
	status  ImportStatus
	code    string
	on      *domain.Date
	capture *NewCapture
}

// importOwner는 명세서를 올린 사람과 고른 계정이다.
type importOwner struct {
	userSub  string
	account  Account
	importID domain.ID
}

// lines는 모든 줄을 결제로 바꾼다. 같은 파일이면 언제 읽어도 결과가 같다. 결제의 ID만 새로 만든다.
func (l importLayout) lines(owner importOwner) ([]importLine, error) {
	result := make([]importLine, 0, len(l.rows))
	ordinals, seen := map[string]int{}, map[string]*NewCapture{}
	for _, record := range l.rows {
		row := l.line(record, owner.account.Currency)
		if row.capture == nil {
			result = append(result, row)
			continue
		}
		capture := row.capture
		id, err := newID()
		if err != nil {
			return nil, err
		}
		capture.ID, capture.AccountID, capture.ImportID = id, &owner.account.ID, &owner.importID
		capture.Detail.Line = &row.line
		key := l.key(record, capture, owner, ordinals)
		capture.DedupKeys = [][]byte{key}
		switch before := seen[string(key)]; {
		case before == nil:
			seen[string(key)] = capture
		case importSame(before, capture):
			row.status, row.code = ImportDuplicate, importRepeated
		default:
			row.status, row.code, row.capture = ImportError, importIDConflict, nil
		}
		result = append(result, row)
	}
	return result, nil
}

func importSame(a, b *NewCapture) bool {
	same := a.OccurredAt == nil && b.OccurredAt == nil || a.OccurredAt != nil && b.OccurredAt != nil && a.OccurredAt.Equal(*b.OccurredAt)
	return same && a.Kind == b.Kind && *a.Amount == *b.Amount && sameValue(a.OccurredOn, b.OccurredOn) && sameValue(a.MerchantText, b.MerchantText)
}

// key는 출처의 거래 번호이고, 없으면 계정, 날짜, 가게, 금액과 그 안에서의 순번이다.
// 줄 번호를 쓰면 기간이 겹치는 파일에서 같은 결제를 찾지 못한다. 거래 번호도 계정이 다르면 다른 결제로 본다.
func (l importLayout) key(record importRecord, capture *NewCapture, owner importOwner, ordinals map[string]int) []byte {
	fields, ordinal := l.spec.dedup(capture.Detail.ExternalID != "")
	parts := []string{owner.userSub, string(CaptureCSV), owner.account.ID.String()}
	for _, field := range fields {
		value := l.cell(record, field)
		switch {
		case field == "date":
			value, _ = l.spec.canonicalDate(value)
		case slices.Contains(importAmountRoles, field):
			if minor, found, err := importAmount(value, owner.account.Currency); err == nil {
				value = ""
				if found {
					value = strconv.FormatInt(minor, 10)
				}
			}
		}
		parts = append(parts, field, value)
	}
	if ordinal {
		group := string(secret.Digest(parts...))
		ordinals[group]++
		parts = append(parts, "ordinal", strconv.Itoa(ordinals[group]))
	}
	return secret.Digest(parts...)
}

// cell은 그 역할의 값이다. 열이 없거나 「-」만 있으면 빈 글이다.
func (l importLayout) cell(record importRecord, role string) string {
	at, ok := l.roles[role]
	if !ok || at >= len(record.cells) {
		return ""
	}
	value := strings.TrimSpace(record.cells[at])
	if value == "-" {
		return ""
	}
	return value
}

func importMatches(record importRecord, conditions map[int]string) bool {
	for at, want := range conditions {
		if at < len(record.cells) && importCell(record.cells[at]) == want {
			return true
		}
	}
	return false
}

func (l importLayout) line(record importRecord, currency string) importLine {
	row := importLine{line: record.line}
	stop := func(status ImportStatus, code string) importLine {
		row.status, row.code = status, code
		return row
	}
	if record.broken {
		return stop(ImportError, importMalformed)
	}
	text := l.cell(record, "date")
	at, timed, ok := l.spec.date(importCell(text))
	if !ok {
		if text == "" || l.spec.SkipRowsWithoutDate {
			return stop(ImportSkipped, importNoDate)
		}
		return stop(ImportError, importBadDate)
	}
	on := domain.Date(at.Format(time.DateOnly))
	row.on = &on
	if len(record.cells) > l.width {
		return stop(ImportError, importTooWide)
	}
	if importMatches(record, l.exclude) {
		return stop(ImportSkipped, importExcluded)
	}
	capture := &NewCapture{Source: CaptureCSV, OccurredTZ: homeZone, OccurredOn: &on}
	if currency == "KRW" { // 서울과 도쿄는 시차가 없다.
		capture.OccurredTZ = "Asia/Seoul"
	}
	if timed {
		capture.OccurredAt, capture.OccurredOn = &at, nil
	}
	if status, code := l.amount(record, currency, capture); code != "" {
		return stop(status, code)
	}
	for _, role := range []string{"merchant", "item", "kind"} {
		if name := l.cell(record, role); name != "" {
			capture.MerchantText = &name
			break
		}
	}
	capture.Detail.ExternalID = l.cell(record, "external_id")
	capture.Detail.Category = l.cell(record, "category")
	capture.Detail.Subcategory = l.cell(record, "subcategory")
	capture.Detail.Installment = l.cell(record, "installment")
	if fee, found, err := importAmount(l.cell(record, "fee"), currency); err == nil && found {
		capture.Detail.FeeMinor = &fee
	}
	row.capture = capture
	return row
}

// amount는 금액과 방향을 정한다. 계정에서 나가면 payment나 transfer, 들어오면 refund나 charge이다.
// 수집 종류에는 수입이 없으므로 급여처럼 들어온 돈도 refund가 된다.
func (l importLayout) amount(record importRecord, currency string, capture *NewCapture) (ImportStatus, string) {
	code := strings.ToUpper(importCell(l.cell(record, "currency")))
	if code == "" {
		code = currency
	}
	if _, err := money.CurrencyExponent(code); err != nil {
		return ImportError, importBadCurrency
	}
	local := ""
	if code != currency && l.cell(record, "original") != "" { // 금액은 계정의 통화로 바꾼 값이고 원래 금액이 따로 있다.
		local, code = code, currency
	}
	var flow int64 // 음수이면 계정에서 나간 돈이다
	zero, used, moved := false, 0, false
	for _, part := range []struct {
		role string
		sign int64
	}{{"out", -1}, {"in", 1}, {"signed", 1}, {"transfer_amount", -1}} {
		if part.role == "transfer_amount" && used > 0 {
			break
		}
		minor, found, err := importAmount(l.cell(record, part.role), code)
		if err != nil {
			return ImportError, importBadAmount
		}
		if !found {
			continue
		}
		if minor == 0 {
			zero = true
			continue
		}
		flow, moved = part.sign*minor, part.role == "transfer_amount"
		used++
	}
	switch {
	case used > 1:
		return ImportError, importBothAmounts
	case used == 0 && zero:
		return ImportSkipped, importZero
	case used == 0:
		return ImportError, importNoAmount
	}
	kind := strings.ToLower(importCell(l.cell(record, "kind")))
	topUp := strings.Contains(kind, "チャージ") || strings.Contains(kind, "충전")
	moved = moved || topUp || kind == "transfer" || importMatches(record, l.move)
	other := "to"
	switch {
	case flow < 0 && moved:
		capture.Kind = CaptureTransfer
	case flow < 0:
		capture.Kind = CapturePayment
	case moved:
		capture.Kind, other = CaptureCharge, "from"
	default:
		capture.Kind = CaptureRefund
	}
	if name := l.cell(record, other); moved && name != "" {
		capture.Detail.Counterparty = &name
	}
	capture.Amount = &money.Money{Minor: max(flow, -flow), Currency: code}
	source := l.cell(record, "original")
	if local == "" {
		local, source = strings.ToUpper(importCell(l.cell(record, "foreign_currency"))), l.cell(record, "foreign_out")
	}
	if _, err := money.CurrencyExponent(local); err == nil && local != code {
		if minor, found, err := importAmount(source, local); err == nil && found && minor != 0 {
			minor = max(minor, -minor)
			capture.Detail.LocalMinor, capture.Detail.LocalCode = &minor, local
			if rate := strings.ReplaceAll(importCell(l.cell(record, "rate")), ",", ""); importRate.MatchString(rate) {
				capture.Detail.Rate = rate
			}
		}
	}
	return "", ""
}

// date는 파일의 날짜이다. 시각이 있는 형식이면 timed가 참이다.
func (s importSpec) date(value string) (at time.Time, timed, ok bool) {
	formats := s.DateFormats
	if len(formats) == 0 {
		formats = importDateFormats
	}
	for _, layout := range formats {
		at, err := time.ParseInLocation(layout, value, homeLocation)
		if err == nil && at.Year() >= 1990 && at.Year() < 2100 {
			return at, strings.Contains(layout, "15"), true
		}
	}
	return time.Time{}, false, false
}

// canonicalDate는 형식이 달라도 같은 날짜와 시각이면 같은 글이다.
func (s importSpec) canonicalDate(value string) (string, bool) {
	at, timed, ok := s.date(importCell(value))
	if !ok {
		return value, false
	}
	if timed {
		return at.Format(time.DateTime), true
	}
	return at.Format(time.DateOnly), true
}

// importAmount는 금액을 통화의 최소 단위로 바꾼다. 비어 있으면 found가 거짓이다.
func importAmount(value, currency string) (minor int64, found bool, err error) {
	value = importSymbol.Replace(importCell(value))
	if value == "" || value == "-" {
		return 0, false, nil
	}
	negative := false
	if inner, ok := strings.CutPrefix(value, "("); ok {
		if value, ok = strings.CutSuffix(inner, ")"); !ok {
			return 0, false, invalid("금액")
		}
		negative = true
	} else if rest, ok := strings.CutPrefix(value, "-"); ok {
		value, negative = rest, true
	} else {
		value = strings.TrimPrefix(value, "+")
	}
	exponent, err := money.CurrencyExponent(currency)
	if err != nil {
		return 0, false, moneyError(err)
	}
	digits := importNumber.FindStringSubmatch(value)
	if digits == nil {
		return 0, false, invalid("금액")
	}
	fraction := strings.TrimRight(digits[2], "0")
	if len(fraction) > exponent {
		return 0, false, invalid("금액의 소수")
	}
	whole, ok := new(big.Int).SetString(digits[1]+fraction+strings.Repeat("0", exponent-len(fraction)), 10)
	if !ok || !whole.IsInt64() || whole.Int64() > maxMinor {
		return 0, false, fmt.Errorf("%w: 금액의 범위", domain.ErrValidation)
	}
	minor = whole.Int64()
	if negative {
		minor = -minor
	}
	return minor, true, nil
}
