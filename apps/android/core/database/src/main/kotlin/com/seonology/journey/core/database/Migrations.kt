package com.seonology.journey.core.database

import androidx.room3.migration.Migration
import androidx.sqlite.SQLiteConnection
import androidx.sqlite.execSQL

/*
 * DB의 버전을 올리는 코드. 휴대폰에는 아직 보내지 않은 변경(`outbox`)과 사진(`upload_items`)이 있으므로
 * `fallbackToDestructiveMigration`은 쓰지 않는다. SQL은 `schemas/`의 새 버전 JSON에 있는 문장과 같아야 한다.
 */

/**
 * 1.16.0에서 1.17.0으로. 가계부와 영수증의 테이블을 더하고 `transactions`에 열을 추가한다.
 * 동기화 종류가 늘어 앱을 올린 뒤 처음부터 다시 받으므로, 추가한 열은 그때 채워진다.
 */
internal val MIGRATION_1_2 = object : Migration(1, 2) {
    override suspend fun migrate(connection: SQLiteConnection) = LEDGER_TABLES.forEach { connection.execSQL(it) }
}

/**
 * 1.17.0에서 1.18.0으로. 장소와 방문의 테이블을 더하고 일정 카드에 좌표의 출처를 추가한다.
 * 출처는 저장된 JSON에서 바로 채운다. 비워 두면 다시 받기 전까지 Google과 카카오의 좌표가 직접 찍은 핀으로 보여 지오펜스에 등록된다.
 */
internal val MIGRATION_2_3 = object : Migration(2, 3) {
    override suspend fun migrate(connection: SQLiteConnection) = PLACE_TABLES.forEach { connection.execSQL(it) }
}

/**
 * 1.18.0에서 1.19.0으로. 앨범, 이동 경로, 자동 올리기의 테이블을 더하고 올릴 파일과 사진에 열을 추가한다.
 * 사진의 새 열은 저장된 JSON에서 바로 채운다. 그래서 다시 받기 전에도 인터넷 없이 지도에 사진이 나온다.
 */
internal val MIGRATION_3_4 = object : Migration(3, 4) {
    override suspend fun migrate(connection: SQLiteConnection) = MEDIA_TABLES.forEach { connection.execSQL(it) }
}

private val LEDGER_TABLES = listOf(
    "ALTER TABLE `transactions` ADD COLUMN `currency` TEXT NOT NULL DEFAULT 'JPY'",
    "ALTER TABLE `transactions` ADD COLUMN `totalMinor` INTEGER NOT NULL DEFAULT 0",
    "ALTER TABLE `transactions` ADD COLUMN `originalMinor` INTEGER",
    "ALTER TABLE `transactions` ADD COLUMN `originalCurrency` TEXT",
    "ALTER TABLE `transactions` ADD COLUMN `estimated` INTEGER NOT NULL DEFAULT 0",
    "ALTER TABLE `transactions` ADD COLUMN `reviewState` TEXT NOT NULL DEFAULT 'confirmed'",
    "ALTER TABLE `transactions` ADD COLUMN `occurredAt` TEXT NOT NULL DEFAULT ''",
    "ALTER TABLE `transactions` ADD COLUMN `occurredTz` TEXT NOT NULL DEFAULT 'Asia/Tokyo'",
    "ALTER TABLE `transactions` ADD COLUMN `scope` TEXT NOT NULL DEFAULT 'shared'",
    "ALTER TABLE `transactions` ADD COLUMN `oneOff` INTEGER NOT NULL DEFAULT 0",
    "ALTER TABLE `transactions` ADD COLUMN `refundOf` TEXT",
    "ALTER TABLE `transactions` ADD COLUMN `hidden` INTEGER NOT NULL DEFAULT 0",
    "CREATE INDEX IF NOT EXISTS `index_transactions_reviewState_bookedOn` ON `transactions` (`reviewState`, `bookedOn`)",
    "CREATE INDEX IF NOT EXISTS `index_transactions_refundOf` ON `transactions` (`refundOf`)",
    """
    CREATE TABLE IF NOT EXISTS `transaction_entries` (
      `transactionId` TEXT NOT NULL, `position` INTEGER NOT NULL, `accountId` TEXT NOT NULL, `amountMinor` INTEGER NOT NULL,
      `baseMinorJpy` INTEGER NOT NULL, `originalMinor` INTEGER, `originalCurrency` TEXT, `estimated` INTEGER NOT NULL,
      PRIMARY KEY(`transactionId`, `position`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_transaction_entries_accountId_transactionId` ON `transaction_entries` (`accountId`, `transactionId`)",
    """
    CREATE TABLE IF NOT EXISTS `transaction_splits` (
      `transactionId` TEXT NOT NULL, `position` INTEGER NOT NULL, `categoryId` TEXT NOT NULL, `amountMinor` INTEGER NOT NULL,
      `currency` TEXT NOT NULL, `baseMinorJpy` INTEGER NOT NULL, `receiptItemId` TEXT, `memo` TEXT, PRIMARY KEY(`transactionId`, `position`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_transaction_splits_categoryId_transactionId` ON `transaction_splits` (`categoryId`, `transactionId`)",
    """
    CREATE TABLE IF NOT EXISTS `accounts` (
      `id` TEXT NOT NULL, `name` TEXT NOT NULL, `kind` TEXT NOT NULL, `currency` TEXT NOT NULL, `ownerSub` TEXT, `visibility` TEXT NOT NULL,
      `inNetWorth` INTEGER NOT NULL, `fxFeeBps` INTEGER NOT NULL, `sortOrder` INTEGER NOT NULL, `closedAt` TEXT,
      `balanceMinor` INTEGER NOT NULL, `balanceOn` TEXT NOT NULL, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_accounts_sortOrder` ON `accounts` (`sortOrder`)",
    """
    CREATE TABLE IF NOT EXISTS `categories` (
      `id` TEXT NOT NULL, `parentId` TEXT, `code` TEXT NOT NULL, `nameKo` TEXT NOT NULL, `nameJa` TEXT NOT NULL, `flow` TEXT NOT NULL,
      `costType` TEXT NOT NULL, `icon` TEXT NOT NULL, `sortOrder` INTEGER NOT NULL, `archived` INTEGER NOT NULL, `payload` TEXT NOT NULL,
      PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_categories_sortOrder` ON `categories` (`sortOrder`)",
    """
    CREATE TABLE IF NOT EXISTS `merchants` (
      `id` TEXT NOT NULL, `name` TEXT NOT NULL, `nameKo` TEXT, `searchText` TEXT NOT NULL, `regNo` TEXT, `defaultCategoryId` TEXT,
      `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_merchants_regNo` ON `merchants` (`regNo`)",
    """
    CREATE TABLE IF NOT EXISTS `category_rules` (
      `id` TEXT NOT NULL, `field` TEXT NOT NULL, `operator` TEXT NOT NULL, `value` TEXT NOT NULL, `categoryId` TEXT NOT NULL, `scope` TEXT,
      `priority` INTEGER NOT NULL, `source` TEXT NOT NULL, `enabled` INTEGER NOT NULL, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_category_rules_priority` ON `category_rules` (`priority`)",
    """
    CREATE TABLE IF NOT EXISTS `budgets` (
      `id` TEXT NOT NULL, `kind` TEXT NOT NULL, `month` TEXT, `tripId` TEXT, `categoryId` TEXT, `ownerSub` TEXT,
      `amountMinor` INTEGER NOT NULL, `currency` TEXT NOT NULL, `rollover` TEXT NOT NULL, `carriedMinor` INTEGER NOT NULL,
      `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_budgets_month` ON `budgets` (`month`)",
    "CREATE INDEX IF NOT EXISTS `index_budgets_tripId` ON `budgets` (`tripId`)",
    """
    CREATE TABLE IF NOT EXISTS `household_settings` (
      `id` TEXT NOT NULL, `baseCurrency` TEXT NOT NULL, `monthStartDay` INTEGER NOT NULL, `shareMode` TEXT NOT NULL, `payload` TEXT NOT NULL,
      PRIMARY KEY(`id`))
    """,
    """
    CREATE TABLE IF NOT EXISTS `receipt_scans` (
      `id` TEXT NOT NULL, `state` TEXT NOT NULL, `tripId` TEXT, `private` INTEGER NOT NULL, `failureCode` TEXT, `createdAtMs` INTEGER NOT NULL,
      `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_receipt_scans_state_createdAtMs` ON `receipt_scans` (`state`, `createdAtMs`)",
    """
    CREATE TABLE IF NOT EXISTS `receipts` (
      `id` TEXT NOT NULL, `scanId` TEXT NOT NULL, `seq` INTEGER NOT NULL, `transactionId` TEXT, `kind` TEXT NOT NULL,
      `reviewState` TEXT NOT NULL, `merchantName` TEXT, `issuedOn` TEXT, `totalMinor` INTEGER, `currency` TEXT, `private` INTEGER NOT NULL,
      `createdAtMs` INTEGER NOT NULL, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_receipts_scanId_seq` ON `receipts` (`scanId`, `seq`)",
    "CREATE INDEX IF NOT EXISTS `index_receipts_transactionId` ON `receipts` (`transactionId`)",
    "CREATE INDEX IF NOT EXISTS `index_receipts_reviewState_createdAtMs` ON `receipts` (`reviewState`, `createdAtMs`)",
    """
    CREATE TABLE IF NOT EXISTS `receipt_uploads` (
      `id` TEXT NOT NULL, `request` TEXT NOT NULL, `createKey` TEXT NOT NULL, `submitKey` TEXT NOT NULL, `tripId` TEXT, `state` TEXT NOT NULL,
      `attempts` INTEGER NOT NULL, `nextAttemptAt` INTEGER NOT NULL, `lastError` TEXT, `createdAt` INTEGER NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_receipt_uploads_state_createdAt` ON `receipt_uploads` (`state`, `createdAt`)",
    "CREATE INDEX IF NOT EXISTS `index_receipt_uploads_tripId` ON `receipt_uploads` (`tripId`)",
    """
    CREATE TABLE IF NOT EXISTS `receipt_upload_pages` (
      `uploadId` TEXT NOT NULL, `page` INTEGER NOT NULL, `path` TEXT NOT NULL, `mimeType` TEXT NOT NULL, `byteSize` INTEGER NOT NULL,
      `sha256Hex` TEXT NOT NULL, `url` TEXT, `headers` TEXT, `expiresAt` INTEGER, `sent` INTEGER NOT NULL, PRIMARY KEY(`uploadId`, `page`))
    """,
    """
    CREATE TABLE IF NOT EXISTS `fx_rates` (
      `base` TEXT NOT NULL, `quote` TEXT NOT NULL, `date` TEXT NOT NULL, `rate` TEXT NOT NULL, `source` TEXT NOT NULL,
      `fetchedAt` INTEGER NOT NULL, PRIMARY KEY(`base`, `quote`, `date`))
    """,
    """
    CREATE TABLE IF NOT EXISTS `ledger_snapshots` (
      `kind` TEXT NOT NULL, `key` TEXT NOT NULL, `payload` TEXT NOT NULL, `localSpentMinorJpy` INTEGER NOT NULL, `fetchedAt` INTEGER NOT NULL,
      PRIMARY KEY(`kind`, `key`))
    """,
)

private val PLACE_TABLES = listOf(
    "ALTER TABLE `plan_card` ADD COLUMN `externalProvider` TEXT",
    "UPDATE `plan_card` SET `externalProvider` = json_extract(`payload`, '$.external_provider')",
    """
    CREATE TABLE IF NOT EXISTS `place` (
      `id` TEXT NOT NULL, `source` TEXT NOT NULL, `name` TEXT NOT NULL, `nameKo` TEXT, `nameJa` TEXT, `searchText` TEXT NOT NULL,
      `category` TEXT NOT NULL, `countryCode` TEXT NOT NULL, `areaCode` TEXT, `lat` REAL NOT NULL, `lng` REAL NOT NULL, `openingHours` TEXT,
      `googlePlaceId` TEXT, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_place_category` ON `place` (`category`)",
    "CREATE INDEX IF NOT EXISTS `index_place_areaCode` ON `place` (`areaCode`)",
    """
    CREATE TABLE IF NOT EXISTS `place_profile` (
      `id` TEXT NOT NULL, `alias` TEXT, `memo` TEXT, `hidden` INTEGER NOT NULL, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    """
    CREATE TABLE IF NOT EXISTS `visit` (
      `id` TEXT NOT NULL, `placeId` TEXT, `placeName` TEXT NOT NULL, `tripId` TEXT, `cardId` TEXT, `state` TEXT NOT NULL,
      `source` TEXT NOT NULL, `arrivedAtMs` INTEGER NOT NULL, `visitedOn` TEXT NOT NULL, `areaCode` TEXT, `lat` REAL, `lng` REAL,
      `spentMinorJpy` INTEGER, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_visit_placeId_arrivedAtMs` ON `visit` (`placeId`, `arrivedAtMs`)",
    "CREATE INDEX IF NOT EXISTS `index_visit_visitedOn` ON `visit` (`visitedOn`)",
    "CREATE INDEX IF NOT EXISTS `index_visit_state_arrivedAtMs` ON `visit` (`state`, `arrivedAtMs`)",
    "CREATE INDEX IF NOT EXISTS `index_visit_tripId` ON `visit` (`tripId`)",
    """
    CREATE TABLE IF NOT EXISTS `visit_dish` (
      `id` TEXT NOT NULL, `visitId` TEXT NOT NULL, `name` TEXT NOT NULL, `nameKo` TEXT, `priceMinor` INTEGER, `currency` TEXT,
      `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_visit_dish_visitId` ON `visit_dish` (`visitId`)",
    """
    CREATE TABLE IF NOT EXISTS `wish_place` (
      `id` TEXT NOT NULL, `placeId` TEXT NOT NULL, `tripId` TEXT, `notifyNearby` INTEGER NOT NULL, `archived` INTEGER NOT NULL,
      `createdAtMs` INTEGER NOT NULL, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_wish_place_placeId` ON `wish_place` (`placeId`)",
    """
    CREATE TABLE IF NOT EXISTS `private_zone` (
      `id` TEXT NOT NULL, `label` TEXT NOT NULL, `lat` REAL NOT NULL, `lng` REAL NOT NULL, `radiusM` INTEGER NOT NULL,
      `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    """
    CREATE TABLE IF NOT EXISTS `geofence_item` (
      `id` TEXT NOT NULL, `kind` TEXT NOT NULL, `refId` TEXT NOT NULL, `name` TEXT NOT NULL, `lat` REAL NOT NULL, `lng` REAL NOT NULL,
      `radiusM` INTEGER NOT NULL, `transition` TEXT NOT NULL, `dwellMinutes` INTEGER, `expiresAtMs` INTEGER NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_geofence_item_kind` ON `geofence_item` (`kind`)",
    """
    CREATE TABLE IF NOT EXISTS `discover_snapshot` (
      `kind` TEXT NOT NULL, `key` TEXT NOT NULL, `payload` TEXT NOT NULL, `fetchedAt` INTEGER NOT NULL, PRIMARY KEY(`kind`, `key`))
    """,
    """
    CREATE TABLE IF NOT EXISTS `visit_batch` (
      `id` TEXT NOT NULL, `body` TEXT NOT NULL, `count` INTEGER NOT NULL, `state` TEXT NOT NULL, `attempts` INTEGER NOT NULL,
      `nextAttemptAt` INTEGER NOT NULL, `createdAt` INTEGER NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_visit_batch_state_createdAt` ON `visit_batch` (`state`, `createdAt`)",
)

private val MEDIA_TABLES = listOf(
    "ALTER TABLE `upload_items` ADD COLUMN `priority` INTEGER NOT NULL DEFAULT 0",
    "ALTER TABLE `upload_items` ADD COLUMN `allowMetered` INTEGER NOT NULL DEFAULT 0",
    "ALTER TABLE `upload_items` ADD COLUMN `paused` INTEGER NOT NULL DEFAULT 0",
    "ALTER TABLE `upload_items` ADD COLUMN `nextAttemptAt` INTEGER NOT NULL DEFAULT 0",
    "ALTER TABLE `media` ADD COLUMN `durationMs` INTEGER",
    "ALTER TABLE `media` ADD COLUMN `originalState` TEXT",
    "ALTER TABLE `media` ADD COLUMN `processingStatus` TEXT",
    "ALTER TABLE `media` ADD COLUMN `lat` REAL",
    "ALTER TABLE `media` ADD COLUMN `lng` REAL",
    """
    UPDATE `media` SET `durationMs` = json_extract(`payload`, '$.duration_ms'), `originalState` = json_extract(`payload`, '$.original_state'),
      `processingStatus` = json_extract(`payload`, '$.processing_status'),
      `lat` = json_extract(`payload`, '$.geom.lat'), `lng` = json_extract(`payload`, '$.geom.lng')
    """,
    """
    CREATE TABLE IF NOT EXISTS `album` (
      `id` TEXT NOT NULL, `title` TEXT NOT NULL, `tripId` TEXT, `coverMediaId` TEXT, `itemCount` INTEGER NOT NULL,
      `updatedAtMs` INTEGER NOT NULL, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_album_tripId` ON `album` (`tripId`)",
    "CREATE INDEX IF NOT EXISTS `index_album_updatedAtMs` ON `album` (`updatedAtMs`)",
    """
    CREATE TABLE IF NOT EXISTS `album_item` (
      `albumId` TEXT NOT NULL, `mediaId` TEXT NOT NULL, `position` INTEGER NOT NULL, PRIMARY KEY(`albumId`, `mediaId`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_album_item_albumId_position` ON `album_item` (`albumId`, `position`)",
    "CREATE INDEX IF NOT EXISTS `index_album_item_mediaId` ON `album_item` (`mediaId`)",
    """
    CREATE TABLE IF NOT EXISTS `track` (
      `id` TEXT NOT NULL, `tripId` TEXT NOT NULL, `dayId` TEXT, `userSub` TEXT NOT NULL, `mode` TEXT NOT NULL, `startedAtMs` INTEGER NOT NULL,
      `endedAtMs` INTEGER NOT NULL, `distanceM` INTEGER NOT NULL, `payload` TEXT NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_track_tripId_startedAtMs` ON `track` (`tripId`, `startedAtMs`)",
    """
    CREATE TABLE IF NOT EXISTS `track_point` (
      `id` INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL, `tripId` TEXT NOT NULL, `recordedAtMs` INTEGER NOT NULL, `lat` REAL NOT NULL,
      `lng` REAL NOT NULL, `accuracyM` REAL NOT NULL, `segment` INTEGER NOT NULL)
    """,
    "CREATE INDEX IF NOT EXISTS `index_track_point_tripId_recordedAtMs` ON `track_point` (`tripId`, `recordedAtMs`)",
    """
    CREATE TABLE IF NOT EXISTS `track_batch` (
      `id` TEXT NOT NULL, `tripId` TEXT NOT NULL, `body` TEXT NOT NULL, `state` TEXT NOT NULL, `attempts` INTEGER NOT NULL,
      `nextAttemptAt` INTEGER NOT NULL, `createdAt` INTEGER NOT NULL, PRIMARY KEY(`id`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_track_batch_state_createdAt` ON `track_batch` (`state`, `createdAt`)",
    "CREATE INDEX IF NOT EXISTS `index_track_batch_tripId` ON `track_batch` (`tripId`)",
    """
    CREATE TABLE IF NOT EXISTS `scan_item` (
      `uri` TEXT NOT NULL, `takenAtMs` INTEGER NOT NULL, `mimeType` TEXT NOT NULL, `byteSize` INTEGER NOT NULL, `lat` REAL, `lng` REAL,
      `tripId` TEXT, `state` TEXT NOT NULL, PRIMARY KEY(`uri`))
    """,
    "CREATE INDEX IF NOT EXISTS `index_scan_item_state_takenAtMs` ON `scan_item` (`state`, `takenAtMs`)",
    "CREATE INDEX IF NOT EXISTS `index_scan_item_takenAtMs` ON `scan_item` (`takenAtMs`)",
    "CREATE INDEX IF NOT EXISTS `index_scan_item_tripId` ON `scan_item` (`tripId`)",
)
