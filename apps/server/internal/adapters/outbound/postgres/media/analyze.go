package media

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// AnalyzeStore는 media.analyze, media.group, 문장 검색의 저장소이다.
type AnalyzeStore struct{ kit.Source }

var (
	_ app.AnalyzeStore = AnalyzeStore{}
	_ app.GroupStore   = AnalyzeStore{}
	_ app.SearchStore  = AnalyzeStore{}
)

func scanEmbedded(row Row, extra ...any) (domain.MediaItem, error) {
	var embedding *pgvector.Vector
	item, err := ScanItem(row, append([]any{&embedding}, extra...)...)
	if err != nil || embedding == nil {
		return item, err
	}
	if len(embedding.Slice()) != len(domain.Embedding{}) {
		return item, errors.New("invalid stored embedding dimension")
	}
	item.Embedding = (*domain.Embedding)(embedding.Slice())
	return item, nil
}

func embeddingVector(embedding *domain.Embedding) *pgvector.Vector {
	if embedding == nil {
		return nil
	}
	value := pgvector.NewVector(embedding[:])
	return &value
}

func (s AnalyzeStore) AnalyzeSource(ctx context.Context, id domain.ID) (app.AnalyzeSource, error) {
	var source app.AnalyzeSource
	var err error
	source.Item, err = scanEmbedded(s.DB(ctx).QueryRow(ctx, "SELECT "+Columns("m")+`,m.embedding,
			coalesce((SELECT v.r2_key FROM media_variants v WHERE v.media_id=m.id AND v.kind='lg'),m.r2_thumb_lg_key),
			(SELECT v.r2_key FROM media_variants v WHERE v.media_id=m.id AND v.kind='playback'),
			EXISTS (SELECT 1 FROM media_embeddings e WHERE e.media_id=m.id)
		FROM media_items m WHERE m.id=$1`, id), &source.LargeKey, &source.PlaybackKey, &source.HasScenes)
	return source, err
}

func (s AnalyzeStore) SaveCaption(ctx context.Context, id domain.ID, analysis ports.PhotoAnalysis) error {
	tags := analysis.Tags
	if tags == nil {
		tags = []string{}
	}
	_, err := s.DB(ctx).Exec(ctx, `UPDATE media_items SET ai_caption=$2,ai_tags=$3,ai_scene=$4,ai_score=$5,version=version+1,updated_at=now()
		WHERE id=$1 AND ai_caption IS NULL`, id, analysis.Caption, tags, analysis.Scene, analysis.Score)
	return kit.DatabaseError(err)
}

func (s AnalyzeStore) SaveEmbedding(ctx context.Context, id domain.ID, embedding domain.Embedding) error {
	_, err := s.DB(ctx).Exec(ctx, "UPDATE media_items SET embedding=$2,version=version+1,updated_at=now() WHERE id=$1", id, embeddingVector(&embedding))
	return kit.DatabaseError(err)
}

func (s AnalyzeStore) FinishAnalysis(ctx context.Context, id domain.ID, embedding *domain.Embedding, scenes []app.SceneEmbedding) (domain.MediaItem, error) {
	db := s.DB(ctx)
	if _, ok := db.(pgx.Tx); !ok {
		return domain.MediaItem{}, errors.New("finishing an analysis requires a transaction")
	}
	item, err := ScanItem(db.QueryRow(ctx, `UPDATE media_items m SET ai_status='done',embedding=coalesce($2::vector,m.embedding),
			version=m.version+1,updated_at=now() WHERE m.id=$1 RETURNING `+Columns("m"), id, embeddingVector(embedding)))
	if err != nil || len(scenes) == 0 {
		return item, err
	}
	if _, err := db.Exec(ctx, "DELETE FROM media_embeddings WHERE media_id=$1", id); err != nil {
		return item, kit.DatabaseError(err)
	}
	for _, scene := range scenes {
		if _, err := db.Exec(ctx, "INSERT INTO media_embeddings (media_id,frame_ms,embedding) VALUES ($1,$2,$3)", id, scene.Ms, embeddingVector(&scene.Embedding)); err != nil {
			return item, kit.DatabaseError(err)
		}
	}
	return item, nil
}

func (s AnalyzeStore) FailAnalysis(ctx context.Context, id domain.ID) error {
	_, err := s.DB(ctx).Exec(ctx, `UPDATE media_items SET ai_status='failed',version=version+1,updated_at=now()
		WHERE id=$1 AND ai_status='pending'`, id)
	return kit.DatabaseError(err)
}
