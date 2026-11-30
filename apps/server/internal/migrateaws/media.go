package migrateaws

import (
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

type object struct {
	Bucket string
	Key    string
	Size   int64
	ETag   string
}

type objectCopy struct {
	source object
	key    string
	media  row
}

type mediaConverter struct {
	*conversion
	inventory map[string]object
	used      map[string]bool
}

func objectID(bucket, key string) string {
	return bucket + "\x00" + key
}

func (c *conversion) convertMedia(s snapshot, inventory []object) {
	c.p.objectCount = len(inventory)
	m := mediaConverter{conversion: c, inventory: make(map[string]object), used: make(map[string]bool)}
	for _, o := range inventory {
		id := objectID(o.Bucket, o.Key)
		if _, dup := m.inventory[id]; dup {
			c.p.issue("S3", "duplicate inventory key")
		}
		m.inventory[id] = o
	}
	reuploads := m.duplicateUploads(s.tables["media"])
	c.convertRows("media", s.tables["media"], func(r record) error {
		if reuploads[r.id()] {
			c.p.exclude("duplicate-media-upload", "media", r)
			return nil
		}
		return m.mediaRow(r)
	})
	c.convertRows("receipts", s.tables["receipts"], m.receipt)
	for _, r := range s.tables["expenses"] {
		if value := r.text("receiptImage", "receiptS3Key"); value != "" && c.expenses[r.id()] != nil {
			if err := m.expenseReceipt(r, value); err != nil {
				c.p.issue("expenses", err.Error())
			}
		}
	}
	for _, r := range s.tables["reservations"] {
		if key := r.text("attachmentS3Key", "attachmentUrl"); key != "" && c.p.reservationCards[r.id()] != "" {
			if err := m.reservationAttachment(r, key); err != nil {
				c.p.issue("reservations", err.Error())
			}
		}
	}
	for _, r := range s.tables["trips"] {
		trip := c.trips[r.id()]
		if trip == nil {
			continue
		}
		if cover := r.text("coverPhotoId", "coverMediaId", "coverImage", "coverImageUrl"); cover != "" {
			media := c.media[cover]
			if media == nil {
				if o, err := m.locate(cover); err == nil {
					media = m.mediaByObject(o)
				}
			}
			if media == nil || media["trip_id"] != trip["id"] {
				c.p.issue("trips", "unresolved cover media")
			} else {
				trip["cover_media_id"] = media["id"]
			}
		}
	}
	for _, id := range keys(m.inventory) {
		if !m.used[id] {
			o := m.inventory[id]
			c.p.objects = append(c.p.objects, objectCopy{source: o, key: "_legacy_backup/s3-2026/" + o.Bucket + "/" + o.Key})
		}
	}
	destinations := make(map[string]bool)
	sources := make(map[string]bool)
	for _, o := range c.p.objects {
		if destinations[o.key] {
			c.p.issue("S3", "duplicate destination key")
		}
		destinations[o.key] = true
		id := objectID(o.source.Bucket, o.source.Key)
		if sources[id] {
			c.p.issue("S3", "duplicate source copy")
		}
		sources[id] = true
	}
}

// duplicateUploads finds legacy media items that upload the same original bytes (same object
// size and ETag) again to the same trip with the same day, card and expense references.
// media_items allows one row per trip and SHA-256, so only the earliest upload is migrated.
// Later uploads stay in the DynamoDB snapshot backup and their objects in the S3 backup prefix.
func (m *mediaConverter) duplicateUploads(entries []record) map[string]bool {
	type content struct{ trip, refs, etag string }
	type upload struct {
		r    record
		size int64
	}
	kept := make(map[content]upload)
	later := make(map[string]bool)
	for _, r := range entries {
		source, err := m.locate(r.text("s3Key", "fileUrl", "objectKey"))
		etag := strings.Trim(source.ETag, `"`)
		if err != nil || etag == "" || r.id() == "" || r.flag("isCover") {
			continue
		}
		refs := strings.Join([]string{
			r.dayID(), r.text("scheduleId"), r.text("mealId"), r.text("accommodationId"), r.text("expenseId"),
		}, "\x00")
		key := content{r.foreign("tripId", "TRIP"), refs, etag}
		first, seen := kept[key]
		switch {
		case !seen:
			kept[key] = upload{r, source.Size}
		case first.size != source.Size:
			continue
		case uploadedBefore(r, first.r):
			later[first.r.id()] = true
			kept[key] = upload{r, source.Size}
		default:
			later[r.id()] = true
		}
	}
	return later
}

func uploadedBefore(a, b record) bool {
	if ca, cb := a.created(), b.created(); !ca.Equal(cb) {
		return ca.Before(cb)
	}
	return a.id() < b.id()
}

func (m *mediaConverter) locate(value string) (object, error) {
	u, err := url.Parse(value)
	if err != nil || value == "" {
		return object{}, fmt.Errorf("invalid object reference")
	}
	bucket, key := mediaBucket, value
	switch u.Scheme {
	case "http", "https":
		key = strings.TrimPrefix(u.Path, "/")
		if b, remainder, _ := strings.Cut(key, "/"); b == mediaBucket || b == legacyBucket {
			bucket, key = b, remainder
		} else if strings.HasPrefix(u.Hostname(), legacyBucket+".") {
			bucket = legacyBucket
		}
	case "s3":
		bucket, key = u.Host, strings.TrimPrefix(u.Path, "/")
	case "":
	default:
		return object{}, fmt.Errorf("unsupported object reference")
	}
	if o, found := m.inventory[objectID(bucket, key)]; found {
		return o, nil
	}
	return object{}, fmt.Errorf("object reference missing from inventory")
}

func (m *mediaConverter) mediaByObject(src object) row {
	for _, copied := range m.p.objects {
		if copied.source == src && copied.media != nil {
			return copied.media
		}
	}
	return nil
}

func (m *mediaConverter) mediaRow(r record) error {
	trip, day, err := m.tripAndDay(r)
	if err != nil {
		return err
	}
	var receiptExpense row
	if schedule := r.text("scheduleId"); schedule != "" && m.ids["schedules"][schedule] == "" {
		if expense := m.expenses[schedule]; expense != nil && expense["trip_id"] == trip["id"] {
			if explicit := r.text("expenseId"); explicit != "" && explicit != schedule {
				return fmt.Errorf("conflicting expense references")
			}
			if expense["receipt_media_id"] != nil {
				return fmt.Errorf("expense has multiple receipt images")
			}
			receiptExpense = expense
		}
	}
	var card row
	for _, ref := range []struct{ table, field string }{
		{"schedules", "scheduleId"}, {"accommodations", "accommodationId"}, {"meals", "mealId"},
	} {
		if ref.field == "scheduleId" && receiptExpense != nil {
			continue
		}
		if id := r.text(ref.field); id != "" {
			next := m.cards[ref.table+"\x00"+id]
			if next == nil || next["trip_id"] != trip["id"] {
				m.p.issue("media", "missing "+ref.field+" reference")
				continue
			}
			if card != nil && card["id"] != next["id"] {
				return fmt.Errorf("multiple different card references")
			}
			card = next
		}
	}
	if expense := r.text("expenseId"); expense != "" {
		if v := m.expenses[expense]; v == nil || v["trip_id"] != trip["id"] {
			m.p.issue("media", "missing expense reference")
		}
	}
	if day != nil && card != nil && card["day_id"] != nil && rowID(day) != card["day_id"] {
		m.p.issue("media", "card and media refer to different days")
	}
	id := m.ids["media"][r.id()]
	source, err := m.locate(r.text("s3Key", "fileUrl", "objectKey"))
	if err != nil {
		return err
	}
	mediaType := r.text("mediaType", "media_type")
	value, err := m.addMedia(r, id, source, trip, day, rowID(card), mediaType)
	if err != nil {
		return err
	}
	if receiptExpense != nil {
		receiptExpense["receipt_media_id"] = value["id"]
		m.p.receiptLinks++
	}
	m.media[r.id()] = value
	m.p.converted("media")
	if r.flag("isCover") {
		if trip["cover_media_id"] != nil && trip["cover_media_id"] != id {
			m.p.issue("trips", "multiple media marked as cover")
		}
		trip["cover_media_id"] = id
	}
	return nil
}

func (m *mediaConverter) addMedia(r record, id string, source object, trip, day row, cardID any, mediaType string) (row, error) {
	if id == "" {
		return nil, fmt.Errorf("missing media ID")
	}
	if m.mediaByObject(source) != nil {
		return nil, fmt.Errorf("multiple media items use one original object")
	}
	ext, contentType, err := mediaFormat(source.Key, r.text("mimeType", "mime_type"))
	if err != nil {
		return nil, err
	}
	if mediaType == "" {
		switch {
		case strings.HasPrefix(contentType, "image/"):
			mediaType = "photo"
		case strings.HasPrefix(contentType, "video/"):
			mediaType = "video"
		default:
			mediaType = "voucher"
		}
	}
	if mediaType != "photo" && mediaType != "video" && mediaType != "voucher" {
		return nil, fmt.Errorf("unknown media type")
	}
	// The deployed legacy key prefix identifies the uploader when the item omits it.
	parts := strings.Split(source.Key, "/")
	if r.text("uploadedBy", "uploaderSub") == "" && r.text(auditFields()...) == "" &&
		len(parts) == 4 && parts[1] == r.foreign("tripId", "TRIP") && parts[2] == "media" {
		r = cloneRecord(r, "uploadedBy", parts[0])
	}
	sub, err := m.audit(r, trip, append([]string{"uploadedBy", "uploaderSub", "uploader_sub"}, auditFields()...)...)
	if err != nil {
		return nil, err
	}
	geom, err := geo(r)
	if err != nil {
		return nil, err
	}
	location, _ := time.LoadLocation(trip["timezone"].(string))
	var date string
	if day != nil {
		date = day["travel_date"].(string)
	}
	takenAt, err := optionalTimestamp(r.text("takenAt", "taken_at"), location, date)
	if err != nil {
		return nil, fmt.Errorf("invalid media capture time")
	}
	prefix := "trips/" + trip["id"].(string) + "/" + id + "/"
	key := prefix + "original." + ext
	exif := make(map[string]any)
	if v, ok := r["exifRaw"].(map[string]any); ok {
		for k, x := range v {
			exif[k] = x
		}
	}
	for _, field := range []string{"caption", "device", "uploadedFrom", "expenseId", "scheduleId", "mealId", "accommodationId"} {
		putText(exif, field, r.text(field))
	}
	value := row{
		"id": id, "trip_id": trip["id"], "day_id": rowID(day), "card_id": cardID,
		"uploader_sub": sub, "media_type": mediaType, "r2_original_key": key,
		"sha256_hex": nil, "mime_type": contentType, "byte_size": source.Size, "geom": geom,
		"taken_at": takenAt, "taken_tz": nullText(r.text("takenTz", "taken_tz")),
		"camera_make_model": nullText(r.text("cameraMakeModel")), "exif_raw": detailJSON(exif),
		"place_label": nullText(r.text("placeLabel")), "is_favorite": r.flag("isFavorite"),
		"r2_thumb_sm_key": nil, "r2_thumb_lg_key": nil,
		"created_at": timestamp(r.text("createdAt", "created_at"), trip["created_at"].(time.Time)),
	}
	for _, dimension := range []struct{ old, column string }{{"widthPx", "width_px"}, {"heightPx", "height_px"}} {
		if raw := r.text(dimension.old, dimension.column); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 32)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("invalid media dimensions")
			}
			value[dimension.column] = int32(n)
		}
	}
	if thumbRef := r.text("thumbnailS3Key", "thumbnailUrl"); thumbRef != "" {
		thumb, err := m.locate(thumbRef)
		if err != nil {
			return nil, err
		}
		ext, _, err := mediaFormat(thumb.Key, "")
		if err != nil {
			return nil, err
		}
		if ext == "webp" {
			thumbKey := prefix + "thumb-400.webp"
			m.p.objects = append(m.p.objects, objectCopy{source: thumb, key: thumbKey})
			m.used[objectID(thumb.Bucket, thumb.Key)] = true
			value["r2_thumb_sm_key"] = thumbKey
		}
	}
	m.p.objects = append(m.p.objects, objectCopy{source: source, key: key, media: value})
	m.used[objectID(source.Bucket, source.Key)] = true
	m.p.rows["media_items"] = append(m.p.rows["media_items"], value)
	if mediaType == "photo" {
		m.addPhotoJobs(id, value["created_at"].(time.Time))
	}
	return value, nil
}

func (m *mediaConverter) addPhotoJobs(id string, created time.Time) {
	payload := strconv.Quote(id)
	for _, job := range []struct{ name, key string }{
		{"media.extract_exif", "media.extract_exif:" + id}, {"media.analyze", id},
	} {
		m.p.rows["outbox_jobs"] = append(m.p.rows["outbox_jobs"], row{
			"id":       mappedID("outbox_jobs", job.key, created),
			"job_type": job.name, "dedup_key": job.key, "payload": payload,
		})
	}
}

func mediaFormat(key, mime string) (string, string, error) {
	byExt := map[string]string{
		"jpg": "image/jpeg", "png": "image/png", "webp": "image/webp", "mp4": "video/mp4", "webm": "video/webm", "pdf": "application/pdf",
		"heic": "image/heic", "heif": "image/heif", "mov": "video/quicktime",
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(key), "."))
	if ext == "jpeg" {
		ext = "jpg"
	}
	if mime != "" {
		for k, v := range byExt {
			if v == mime && (ext == "" || byExt[ext] == "") {
				ext = k
				break
			}
		}
	}
	if known := byExt[ext]; known != "" && (mime == "" || mime == known || mime == "application/octet-stream") {
		return ext, known, nil
	}
	return "", "", fmt.Errorf("unrecognized or conflicting media extension and MIME type")
}

func (m *mediaConverter) receipt(r record) error {
	expense := m.expenses[r.foreign("expenseId", "EXPENSE")]
	if expense == nil {
		return fmt.Errorf("missing receipt expense")
	}
	if err := m.attachReceipt(r, expense, r.text("s3Key", "fileUrl", "receiptImage", "imageUrl", "objectKey"), m.ids["receipts"][r.id()]); err != nil {
		return err
	}
	m.p.converted("receipts")
	return nil
}

func (m *mediaConverter) expenseReceipt(r record, key string) error {
	expense := m.expenses[r.id()]
	id := mappedID("expense-receipt", r.id(), r.created())
	return m.attachReceipt(r, expense, key, id)
}

func (m *mediaConverter) attachReceipt(r record, expense row, key, id string) error {
	ocr := r.text("ocrText", "ocrResult", "ocr_result", "notes")
	if key != "" {
		o, err := m.locate(key)
		if err != nil {
			return err
		}
		media := m.mediaByObject(o)
		if media != nil {
			if media["trip_id"] != expense["trip_id"] {
				return fmt.Errorf("receipt and expense belong to different trips")
			}
			if media["media_type"] != "voucher" && expense["receipt_media_id"] != media["id"] {
				return fmt.Errorf("receipt object already assigned to non-voucher media")
			}
		}
		if media == nil {
			trip, day := m.tripDayByID(expense["trip_id"], expense["day_id"])
			media, err = m.addMedia(r, id, o, trip, day, expense["card_id"], "voucher")
			if err != nil {
				return err
			}
		}
		if old := expense["receipt_media_id"]; old != nil && old != media["id"] {
			return fmt.Errorf("expense has multiple receipt images")
		}
		expense["receipt_media_id"] = media["id"]
	}
	if ocr == "" && key == "" {
		return fmt.Errorf("empty receipt")
	}
	expense["notes"] = appendNote(expense["notes"], ocr)
	return nil
}

func (m *mediaConverter) reservationAttachment(r record, key string) error {
	source, err := m.locate(key)
	if err != nil {
		return err
	}
	id := m.p.reservationCards[r.id()]
	for _, card := range m.p.rows["plan_cards"] {
		if card["id"] == id {
			if existing := m.mediaByObject(source); existing != nil {
				if existing["trip_id"] != card["trip_id"] ||
					(existing["card_id"] != nil && existing["card_id"] != id) {
					return fmt.Errorf("reservation attachment already linked elsewhere")
				}
				existing["card_id"] = id
				return nil
			}
			trip, day := m.tripDayByID(card["trip_id"], card["day_id"])
			_, err := m.addMedia(r, mappedID("reservation-attachment", r.id(), r.created()), source, trip, day, id, "voucher")
			return err
		}
	}
	return fmt.Errorf("missing reservation card")
}

func (m *mediaConverter) tripDayByID(tripID, dayID any) (row, row) {
	var trip, day row
	for _, t := range m.trips {
		if t["id"] == tripID {
			trip = t
			break
		}
	}
	for _, d := range m.days {
		if d["id"] == dayID {
			day = d
			break
		}
	}
	return trip, day
}
