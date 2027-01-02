package media

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// 조건에 맞지 않는 사진을 건너뛰고도 100장을 채우도록 색인을 이어서 읽는다. 기본값은 가까운 40장만 읽고 멈춘다.
const searchSettings = "SET LOCAL hnsw.ef_search = 200; SET LOCAL hnsw.iterative_scan = relaxed_order"

// searchCursor는 합친 점수와 사진 번호의 위치이다.
type searchCursor struct {
	Score float64   `json:"s"`
	ID    domain.ID `json:"i"`
	// Vector는 앞쪽을 임베딩으로 찾았는지이다. 쪽마다 방법이 다르면 사진이 빠지거나 겹친다.
	Vector bool `json:"v"`
}

func (c searchCursor) Valid() bool { return c.ID.Valid() && c.Score > 0 }

type scoredHit struct {
	app.SearchHit
	score float64
}

func (s AnalyzeStore) Search(ctx context.Context, request app.SearchRequest) (ports.Page[app.SearchHit], error) {
	var page ports.Page[app.SearchHit]
	db := s.DB(ctx)
	if _, ok := db.(pgx.Tx); !ok {
		return page, errors.New("media search requires a transaction")
	}
	limit, cursor, err := kit.CursorParams[searchCursor](request.Filter.PageRequest)
	if err != nil {
		return page, err
	}
	if cursor != nil && cursor.Vector && request.Embedding == nil {
		return page, domain.ErrProviderUnavailable
	}
	if cursor != nil && !cursor.Vector {
		request.Embedding = nil
	}
	if _, err := db.Exec(ctx, searchSettings); err != nil {
		return page, kit.DatabaseError(err)
	}
	sql, args := searchSQL(request, cursor, limit+1)
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return page, kit.DatabaseError(err)
	}
	hits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (scoredHit, error) {
		var hit scoredHit
		return hit, row.Scan(&hit.MediaID, &hit.MatchMs, &hit.score)
	})
	if err != nil {
		return page, kit.DatabaseError(err)
	}
	scored, err := kit.MakeCursorPage(hits, limit, func(hit scoredHit) searchCursor {
		return searchCursor{Score: hit.score, ID: hit.MediaID, Vector: request.Embedding != nil}
	})
	if err != nil {
		return page, err
	}
	page.Items, page.NextCursor = make([]app.SearchHit, 0, len(scored.Items)), scored.NextCursor
	for _, hit := range scored.Items {
		page.Items = append(page.Items, hit.SearchHit)
	}
	return page, nil
}

// arguments는 값을 모으고 SQL의 자리 번호를 준다.
type arguments []any

func (a *arguments) add(value any) string {
	*a = append(*a, value)
	return "$" + strconv.Itoa(len(*a))
}

// searchSQL은 벡터 100장과 글자 100장을 1/(60+순위)로 합친다.
//
//   - photo와 scene은 HNSW 색인의 순서로 읽는다. 색인을 쓰려면 ORDER BY에 거리 계산만 있어야 한다.
//   - scene은 한 동영상의 장면이 모두 나와도 100개가 남도록 600장면까지 읽는다.
//   - relaxed_order는 순서가 조금 어긋날 수 있으므로 near에서 다시 정렬한다.
//   - word는 운영 DB의 로캘이 C라서 pg_trgm을 쓰지 않고 들어 있는 단어의 수로 정렬한다.
func searchSQL(request app.SearchRequest, cursor *searchCursor, limit int) (string, []any) {
	var args arguments
	where := searchFilter(request.Filter, &args)
	near := "near AS (SELECT NULL::uuid AS id,NULL::int AS frame_ms,NULL::bigint AS r WHERE false)"
	if request.Embedding != nil {
		vector := args.add(embeddingVector(request.Embedding)) + "::vector"
		near = `photo AS MATERIALIZED (
			SELECT m.id,m.embedding <=> ` + vector + ` AS d FROM media_items m
			WHERE m.embedding IS NOT NULL AND ` + where + ` ORDER BY m.embedding <=> ` + vector + ` LIMIT 100
		), scene AS MATERIALIZED (
			SELECT e.media_id,e.frame_ms,e.embedding <=> ` + vector + ` AS d FROM media_embeddings e JOIN media_items m ON m.id=e.media_id
			WHERE ` + where + ` ORDER BY e.embedding <=> ` + vector + ` LIMIT 600
		), best AS (
			SELECT DISTINCT ON (media_id) media_id,frame_ms,d FROM scene ORDER BY media_id,d,frame_ms
		), near AS (
			SELECT id,frame_ms,row_number() OVER (ORDER BY d,id) AS r
			FROM (SELECT coalesce(p.id,b.media_id) AS id,b.frame_ms,least(p.d,b.d) AS d FROM photo p FULL JOIN best b ON b.media_id=p.id) v
			ORDER BY r LIMIT 100
		)`
	}
	words := args.add(request.Words)
	after := ""
	if cursor != nil {
		score, id := args.add(cursor.Score)+"::float8", args.add(cursor.ID)+"::uuid"
		after = " WHERE score<" + score + " OR score=" + score + " AND id>" + id
	}
	return `WITH ` + near + `, word AS (
			SELECT id,row_number() OVER (ORDER BY hits DESC,taken_at DESC NULLS LAST,id) AS r
			FROM (SELECT m.id,m.taken_at,(SELECT count(*) FROM unnest(` + words + `::text[]) w WHERE strpos(t.body,w)>0) AS hits
				FROM media_items m LEFT JOIN places p ON p.id=m.place_id
				CROSS JOIN LATERAL (SELECT lower(concat_ws(E'\n',m.ai_caption,array_to_string(m.ai_tags,E'\n'),m.place_label,p.name,p.name_ko,p.name_ja)) AS body OFFSET 0) t
				WHERE ` + where + `) v
			WHERE hits>0 ORDER BY r LIMIT 100
		), scored AS (
			SELECT id,near.frame_ms,coalesce(1/(60+near.r)::float8,0)+coalesce(1/(60+word.r)::float8,0) AS score FROM near FULL JOIN word USING (id)
		)
		SELECT id,frame_ms,score FROM scored` + after + ` ORDER BY score DESC,id LIMIT ` + args.add(limit), args
}

// searchFilter는 사진 m의 조건이다. 값이 있는 조건만 넣어야 색인을 고를 수 있다.
func searchFilter(query ports.MediaListQuery, args *arguments) string {
	where := []string{Live("m")}
	if query.Deleted != nil && *query.Deleted {
		where[0] = "m.deleted_at IS NOT NULL AND " + LiveTrip("m")
	}
	if query.TripID != nil {
		where = append(where, "m.trip_id="+args.add(*query.TripID))
	}
	if query.DayID != nil {
		where = append(where, "m.day_id="+args.add(*query.DayID))
	}
	if query.CardID != nil {
		where = append(where, "m.card_id="+args.add(*query.CardID))
	}
	if query.VisitID != nil {
		where = append(where, "m.visit_id="+args.add(*query.VisitID))
	}
	if query.AlbumID != nil {
		where = append(where, "m.id IN (SELECT i.media_id FROM album_items i WHERE i.album_id="+args.add(*query.AlbumID)+")")
	}
	if query.MediaType != nil {
		where = append(where, "m.media_type="+args.add(*query.MediaType))
	}
	if query.Place != nil {
		where = append(where, "m.place_label="+args.add(*query.Place))
	}
	if query.AITag != nil {
		where = append(where, args.add(*query.AITag)+"=ANY(m.ai_tags)")
	}
	if query.Scene != nil {
		where = append(where, "m.ai_scene="+args.add(*query.Scene))
	}
	if query.Favorite != nil {
		where = append(where, "m.is_favorite="+args.add(*query.Favorite))
	}
	if query.CollapseBursts != nil && *query.CollapseBursts {
		where = append(where, "m.is_group_primary")
	}
	if query.From != nil {
		where = append(where, DayOf("m")+">="+args.add(string(*query.From))+"::text::date")
	}
	if query.To != nil {
		where = append(where, DayOf("m")+"<="+args.add(string(*query.To))+"::text::date")
	}
	if query.NeedsPlayback != nil && *query.NeedsPlayback {
		where = append(where, needsPlayback)
	}
	return strings.Join(where, " AND ")
}
