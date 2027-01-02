-- 5단계. 1~4단계 동안 기존 경로로 올린 사진의 썸네일을 새 표에 옮긴다. 여러 번 실행해도 결과가 같다.
INSERT INTO media_variants (media_id, kind, r2_key, mime_type, byte_size)
SELECT id, 'sm', r2_thumb_sm_key, 'image/webp', 0 FROM media_items WHERE r2_thumb_sm_key IS NOT NULL
UNION ALL
SELECT id, 'lg', r2_thumb_lg_key, 'image/webp', 0 FROM media_items WHERE r2_thumb_lg_key IS NOT NULL
ON CONFLICT DO NOTHING;
