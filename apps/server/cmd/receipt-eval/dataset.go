package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	money "git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
)

const (
	datasetJa     = "jawildtext"
	datasetKo     = "korie"
	datasetCustom = "custom"
)

// dateExclusions는 정답의 날짜가 틀린 표본이다.
var dateExclusions = map[string]string{
	"jawildtext-069": "데이터셋 레이블 오류. 레이블 2016-01-06, 인쇄된 날짜 2026-01-06",
}

const noDateLabel = "정답에 날짜 없음"

type sample struct {
	ID      string   `json:"id"`
	Dataset string   `json:"dataset"`
	Country string   `json:"country"`
	Images  []string `json:"images"` // -dir 기준 경로. 순서가 쪽 번호
	Truth   truth    `json:"truth"`

	exponent int // 정답 통화의 소수 자리 수
	total    int64
}

type truth struct {
	Merchant   *string      `json:"merchant"`
	RegNo      *string      `json:"reg_no"`
	IssuedDate *string      `json:"issued_date"`
	Currency   *string      `json:"currency"`
	Total      *json.Number `json:"total"`
	Items      []truthItem  `json:"items"`
}

type truthItem struct {
	Raw    string       `json:"raw"`
	Amount *json.Number `json:"amount"`

	minor *int64
}

// dateExclusion은 날짜를 채점하지 않는 이유이다. 채점하면 비어 있다.
func (s sample) dateExclusion() string {
	if reason := dateExclusions[s.ID]; reason != "" {
		return reason
	}
	if s.Truth.IssuedDate == nil {
		return noDateLabel
	}
	return ""
}

func (s *sample) prepare() error {
	if s.ID == "" || len(s.Images) == 0 || s.Truth.Currency == nil || s.Truth.Total == nil {
		return errors.New("id, images, currency, total이 필요합니다")
	}
	if !slices.Contains([]string{datasetJa, datasetKo, datasetCustom}, s.Dataset) {
		return errors.New("알 수 없는 dataset입니다")
	}
	for _, name := range s.Images {
		if mimeTypes[strings.ToLower(path.Ext(name))] == "" {
			return errors.New("지원하지 않는 파일 형식입니다")
		}
	}
	if s.Country == "" {
		s.Country = map[string]string{"JPY": "JP", "KRW": "KR"}[*s.Truth.Currency]
	}
	if s.Truth.IssuedDate != nil {
		if _, err := time.Parse(time.DateOnly, *s.Truth.IssuedDate); err != nil {
			return errors.New("issued_date는 YYYY-MM-DD 형식이어야 합니다")
		}
	}
	var err error
	if s.exponent, err = money.CurrencyExponent(*s.Truth.Currency); err != nil {
		return err
	}
	if s.total, err = receipt.MinorUnits(*s.Truth.Total, s.exponent); err != nil {
		return err
	}
	for i, item := range s.Truth.Items {
		if item.Amount == nil {
			continue
		}
		minor, err := receipt.MinorUnits(*item.Amount, s.exponent)
		if err != nil {
			return err
		}
		s.Truth.Items[i].minor = &minor
	}
	return nil
}

var mimeTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp",
	".heic": "image/heic", ".avif": "image/avif", ".pdf": "application/pdf",
}

// loadSamples는 manifest.json과 custom 폴더를 읽는다. custom만 있으면 manifest.json이 없어도 된다.
func loadSamples(root *os.Root, dataset string, limit int) ([]sample, error) {
	var manifest struct {
		Samples []sample `json:"samples"`
	}
	data, err := root.ReadFile("manifest.json")
	if err == nil {
		err = json.Unmarshal(data, &manifest)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("manifest.json: %w", err)
	}
	custom, err := loadCustom(root, manifest.Samples)
	if err != nil {
		return nil, err
	}
	var samples []sample
	seen := map[string]bool{}
	for _, item := range slices.Concat(manifest.Samples, custom) {
		if seen[item.ID] {
			return nil, fmt.Errorf("표본 %s: ID가 중복됩니다", item.ID)
		}
		seen[item.ID] = true
		if dataset != "" && item.Dataset != dataset {
			continue
		}
		if err := item.prepare(); err != nil {
			return nil, fmt.Errorf("표본 %s: %w", item.ID, err)
		}
		for _, name := range item.Images {
			if _, err := root.Stat(name); err != nil {
				return nil, fmt.Errorf("표본 %s: %w", item.ID, err)
			}
		}
		samples = append(samples, item)
	}
	if len(samples) == 0 {
		return nil, errors.New("평가할 표본이 없습니다")
	}
	if limit > 0 && limit < len(samples) {
		samples = samples[:limit]
	}
	return samples, nil
}

// loadCustom은 custom 폴더에서 manifest.json에 없는 사진을 찾는다. 사진과 이름이 같은 .json이 정답이다.
// 정답은 manifest.json의 표본 형식이나 truth의 내용만 적은 형식이다. 여러 쪽이면 images에 custom 폴더 기준 이름을 적는다.
func loadCustom(root *os.Root, listed []sample) ([]sample, error) {
	entries, err := fs.ReadDir(root.FS(), datasetCustom)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("custom 폴더: %w", err)
	}
	used := map[string]bool{}
	for _, item := range listed {
		for _, name := range item.Images {
			used[path.Clean(name)] = true
		}
	}
	images := map[string]string{} // 확장자를 뗀 이름마다 사진 하나
	var labels, photos []string
	for _, entry := range entries {
		name := entry.Name()
		extension := strings.ToLower(filepath.Ext(name))
		stem := name[:len(name)-len(extension)]
		switch {
		case entry.IsDir():
		case extension == ".json":
			labels = append(labels, name)
		case mimeTypes[extension] != "" && !used[path.Join(datasetCustom, name)]:
			if images[stem] != "" {
				return nil, fmt.Errorf("custom/%s: 이름이 같은 사진이 둘 이상입니다", stem)
			}
			images[stem] = name
			photos = append(photos, name)
		}
	}
	var samples []sample
	for _, name := range labels {
		stem := name[:len(name)-len(filepath.Ext(name))]
		if images[stem] == "" {
			continue // manifest.json에 있는 표본의 정답이거나 사진이 없는 파일
		}
		item, err := readCustom(root, name)
		if err != nil {
			return nil, fmt.Errorf("custom/%s: %w", name, err)
		}
		if item.ID == "" {
			item.ID = datasetCustom + "-" + stem
		}
		item.Dataset = datasetCustom
		if len(item.Images) == 0 {
			item.Images = []string{images[stem]}
		}
		for i, image := range item.Images {
			item.Images[i] = path.Join(datasetCustom, strings.TrimPrefix(image, datasetCustom+"/"))
			used[item.Images[i]] = true
		}
		samples = append(samples, item)
	}
	for _, name := range photos {
		if !used[path.Join(datasetCustom, name)] {
			return nil, fmt.Errorf("custom/%s: 정답 JSON이 없습니다", name)
		}
	}
	return samples, nil
}

func readCustom(root *os.Root, name string) (sample, error) {
	data, err := root.ReadFile(path.Join(datasetCustom, name))
	if err != nil {
		return sample{}, err
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(data, &shape); err != nil {
		return sample{}, err
	}
	var item sample
	if _, full := shape["truth"]; full {
		err = json.Unmarshal(data, &item)
	} else {
		err = json.Unmarshal(data, &item.Truth)
	}
	return item, err
}
