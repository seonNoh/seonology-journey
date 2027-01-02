package media

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const (
	maxSearchRunes = 500
	maxSearchWords = 20
	// searchEmbedLimit 안에 임베딩을 받지 못하면 글자로만 찾는다.
	searchEmbedLimit = 8 * time.Second
)

// SearchRequest는 저장소에 보내는 검색 조건이다.
type SearchRequest struct {
	// Filter는 먼저 거를 조건과 쪽 위치이다. Filter.Query는 쓰지 않는다.
	Filter ports.MediaListQuery
	// Words는 서로 다른 단어이며 영문은 소문자이다.
	Words []string
	// Embedding이 nil이면 글자로만 찾는다.
	Embedding *domain.Embedding
}

// SearchStore는 문장 검색의 저장소이다.
type SearchStore interface {
	// Search는 트랜잭션 안에서 부른다. 앞쪽을 임베딩으로 찾았는데 Embedding이 없으면 순서를 이을 수 없으므로 domain.ErrProviderUnavailable이다.
	Search(ctx context.Context, request SearchRequest) (ports.Page[SearchHit], error)
}

// Search는 뜻이 가까운 사진과 단어가 들어 있는 사진의 순위를 합친다. 사진은 두 사람이 함께 보므로 userSub로 거르지 않는다.
func (a *Analyzer) Search(ctx context.Context, _ string, query ports.MediaListQuery) (ports.Page[SearchHit], error) {
	var page ports.Page[SearchHit]
	if query.Query == nil {
		return page, domain.ErrValidation
	}
	text := strings.TrimSpace(*query.Query)
	if text == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > maxSearchRunes {
		return page, domain.ErrValidation
	}
	embedding, err := a.embedText(ctx, text)
	if err != nil {
		return page, err
	}
	request := SearchRequest{Filter: query, Words: searchWords(text), Embedding: embedding}
	err = a.Tx.WithinTx(ctx, func(ctx context.Context) error {
		page, err = a.Searches.Search(ctx, request)
		return err
	})
	return page, err
}

// embedText는 모델이 실패하면 nil을 반환한다. 요청이 취소된 경우만 오류이다.
func (a *Analyzer) embedText(ctx context.Context, text string) (*domain.Embedding, error) {
	err := error(domain.ErrProviderUnavailable)
	var value domain.Embedding
	if a.Embedding != nil {
		limited, cancel := context.WithTimeout(ctx, searchEmbedLimit)
		defer cancel()
		value, err = a.Embedding.EmbedText(limited, text)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err = a.observe("embedding", err); err == nil {
		return &value, nil
	}
	// 검색어는 개인 자료이므로 남기지 않는다.
	a.Log.Warn("media search uses words only", "timeout", errors.Is(err, context.DeadlineExceeded))
	return nil, nil
}

// searchWords는 공백으로 나눈 단어이다. 운영 DB의 로캘 C에서 lower()가 영문만 바꾸므로 여기에서도 영문만 바꾼다.
func searchWords(text string) []string {
	lower := strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, text)
	var words []string
	for _, word := range strings.Fields(lower) {
		if !slices.Contains(words, word) && len(words) < maxSearchWords {
			words = append(words, word)
		}
	}
	return words
}
