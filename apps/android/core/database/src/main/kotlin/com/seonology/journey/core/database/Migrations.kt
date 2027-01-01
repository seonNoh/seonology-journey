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
