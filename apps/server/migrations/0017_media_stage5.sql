-- 5단계. 얼굴 점수, 공유용 사본, 지도와 앨범의 색인을 추가하고 기존 사진의 처리를 등록한다.
ALTER TABLE media_items ADD COLUMN face_score real CHECK (face_score BETWEEN 0 AND 1);  -- 휴대폰이 계산한 값. 얼굴이 없으면 비움
ALTER TABLE media_variants
  DROP CONSTRAINT media_variants_kind_check,
  ADD CONSTRAINT media_variants_kind_check
    CHECK (kind IN ('sm', 'lg', 'poster', 'playback', 'preview', 'motion', 'share'));   -- share는 위치를 뺀 공유용 JPEG
CREATE INDEX media_items_geometry_gix ON media_items USING gist ((geom::geometry)) WHERE deleted_at IS NULL;
CREATE INDEX album_items_media_idx ON album_items (media_id);
CREATE INDEX ledger_attachments_media_idx ON ledger_attachments (media_id);

-- 기존 사진의 촬영 정보와 썸네일을 새 작업으로 채운다. processing_status가 이미 ready이므로 상태로 고르지 않는다.
INSERT INTO outbox_jobs (id, job_type, dedup_key, payload, trip_id, max_attempts)
SELECT journey_uuidv7(), 'media.process', 'media.process:' || id || ':stage5', to_jsonb(id), trip_id, 6
FROM media_items WHERE media_type = 'photo' AND deleted_at IS NULL
ON CONFLICT (dedup_key) DO NOTHING;
