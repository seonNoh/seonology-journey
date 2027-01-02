package com.seonology.journey.core.database

import android.content.Context
import androidx.room3.Database
import androidx.room3.Room
import androidx.room3.RoomDatabase
import androidx.room3.withWriteTransaction
import androidx.sqlite.SQLiteDriver
import androidx.sqlite.driver.bundled.BundledSQLiteDriver
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.Dispatchers
import javax.inject.Singleton

@Database(
    entities = [
        OutboxEntry::class, SyncIndex::class, SyncState::class, IdAlias::class, TransactionRow::class, UploadItem::class,
        TripRow::class, TripDayRow::class, PlanCardRow::class, ChecklistRow::class, ChecklistTemplateRow::class, MediaRow::class,
        UserSettingsRow::class, NotificationRow::class,
        TransactionEntryRow::class, TransactionSplitRow::class, AccountRow::class, CategoryRow::class, MerchantRow::class, CategoryRuleRow::class,
        BudgetRow::class, HouseholdSettingsRow::class, ReceiptScanRow::class, ReceiptRow::class, ReceiptUploadRow::class, ReceiptUploadPageRow::class,
        FxRateRow::class, LedgerSnapshotRow::class,
        PlaceRow::class, PlaceProfileRow::class, VisitRow::class, VisitDishRow::class, WishPlaceRow::class, PrivateZoneRow::class,
        GeofenceItemRow::class, DiscoverSnapshotRow::class, VisitBatchRow::class,
        AlbumRow::class, AlbumItemRow::class, TrackRow::class, TrackPointRow::class, TrackBatchRow::class, ScanItemRow::class,
    ],
    version = 4,
    exportSchema = true,
)
abstract class JourneyDatabase : RoomDatabase() {
    abstract fun outbox(): OutboxDao
    abstract fun sync(): SyncDao
    abstract fun transactions(): TransactionDao
    abstract fun uploads(): UploadDao
    abstract fun trips(): TripDao
    abstract fun tripDays(): TripDayDao
    abstract fun planCards(): PlanCardDao
    abstract fun checklists(): ChecklistDao
    abstract fun checklistTemplates(): ChecklistTemplateDao
    abstract fun media(): MediaDao
    abstract fun userSettings(): UserSettingsDao
    abstract fun notifications(): NotificationDao
    abstract fun accounts(): AccountDao
    abstract fun categories(): CategoryDao
    abstract fun merchants(): MerchantDao
    abstract fun categoryRules(): CategoryRuleDao
    abstract fun budgets(): BudgetDao
    abstract fun householdSettings(): HouseholdSettingsDao
    abstract fun receiptScans(): ReceiptScanDao
    abstract fun receipts(): ReceiptDao
    abstract fun receiptUploads(): ReceiptUploadDao
    abstract fun fxRates(): FxRateDao
    abstract fun ledgerSnapshots(): LedgerSnapshotDao
    abstract fun places(): PlaceDao
    abstract fun placeProfiles(): PlaceProfileDao
    abstract fun visits(): VisitDao
    abstract fun visitDishes(): VisitDishDao
    abstract fun wishPlaces(): WishPlaceDao
    abstract fun privateZones(): PrivateZoneDao
    abstract fun geofenceItems(): GeofenceItemDao
    abstract fun discoverSnapshots(): DiscoverSnapshotDao
    abstract fun visitBatches(): VisitBatchDao
    abstract fun albums(): AlbumDao
    abstract fun tracks(): TrackDao
    abstract fun trackPoints(): TrackPointDao
    abstract fun trackBatches(): TrackBatchDao
    abstract fun scanItems(): ScanItemDao

    /** 로그아웃할 때 모든 자료와 전송 대기열을 지운다. 열려 있는 DB의 파일은 지울 수 없어 내용을 비운다. */
    suspend fun wipe() = clearAllTables()
}

/** 화면 자료와 전송 대기열을 한 번에 바꾸는 트랜잭션 */
fun interface Transactor {
    suspend fun run(block: suspend () -> Unit)
}

/** 앱에 SQLite를 함께 넣어 휴대폰마다 다른 버전을 쓰지 않는다. JVM 시험에서는 이 모듈만 바꾼다. */
@Module
@InstallIn(SingletonComponent::class)
object DriverModule {
    @Provides
    fun driver(): SQLiteDriver = BundledSQLiteDriver()
}

@Module
@InstallIn(SingletonComponent::class)
object DatabaseModule {
    /** 1.15.1의 `journey.db`와 섞이지 않게 새 파일을 쓴다. 옛 파일에서는 전송 대기 사진만 옮긴다. */
    @Provides
    @Singleton
    fun database(@ApplicationContext context: Context, driver: SQLiteDriver): JourneyDatabase =
        Room.databaseBuilder<JourneyDatabase>(context, "journey-v2.db")
            .setDriver(driver)
            .setQueryCoroutineContext(Dispatchers.IO)
            .addMigrations(MIGRATION_1_2, MIGRATION_2_3, MIGRATION_3_4)
            .build()

    @Provides
    fun transactor(db: JourneyDatabase) = Transactor { block -> db.withWriteTransaction { block() } }

    @Provides
    fun outbox(db: JourneyDatabase) = db.outbox()

    @Provides
    fun sync(db: JourneyDatabase) = db.sync()

    @Provides
    fun transactions(db: JourneyDatabase) = db.transactions()

    @Provides
    fun uploads(db: JourneyDatabase) = db.uploads()

    @Provides
    fun trips(db: JourneyDatabase) = db.trips()

    @Provides
    fun tripDays(db: JourneyDatabase) = db.tripDays()

    @Provides
    fun planCards(db: JourneyDatabase) = db.planCards()

    @Provides
    fun checklists(db: JourneyDatabase) = db.checklists()

    @Provides
    fun checklistTemplates(db: JourneyDatabase) = db.checklistTemplates()

    @Provides
    fun media(db: JourneyDatabase) = db.media()

    @Provides
    fun userSettings(db: JourneyDatabase) = db.userSettings()

    @Provides
    fun notifications(db: JourneyDatabase) = db.notifications()

    @Provides
    fun accounts(db: JourneyDatabase) = db.accounts()

    @Provides
    fun categories(db: JourneyDatabase) = db.categories()

    @Provides
    fun merchants(db: JourneyDatabase) = db.merchants()

    @Provides
    fun categoryRules(db: JourneyDatabase) = db.categoryRules()

    @Provides
    fun budgets(db: JourneyDatabase) = db.budgets()

    @Provides
    fun householdSettings(db: JourneyDatabase) = db.householdSettings()

    @Provides
    fun receiptScans(db: JourneyDatabase) = db.receiptScans()

    @Provides
    fun receipts(db: JourneyDatabase) = db.receipts()

    @Provides
    fun receiptUploads(db: JourneyDatabase) = db.receiptUploads()

    @Provides
    fun fxRates(db: JourneyDatabase) = db.fxRates()

    @Provides
    fun ledgerSnapshots(db: JourneyDatabase) = db.ledgerSnapshots()

    @Provides
    fun places(db: JourneyDatabase) = db.places()

    @Provides
    fun placeProfiles(db: JourneyDatabase) = db.placeProfiles()

    @Provides
    fun visits(db: JourneyDatabase) = db.visits()

    @Provides
    fun visitDishes(db: JourneyDatabase) = db.visitDishes()

    @Provides
    fun wishPlaces(db: JourneyDatabase) = db.wishPlaces()

    @Provides
    fun privateZones(db: JourneyDatabase) = db.privateZones()

    @Provides
    fun geofenceItems(db: JourneyDatabase) = db.geofenceItems()

    @Provides
    fun discoverSnapshots(db: JourneyDatabase) = db.discoverSnapshots()

    @Provides
    fun visitBatches(db: JourneyDatabase) = db.visitBatches()

    @Provides
    fun albums(db: JourneyDatabase) = db.albums()

    @Provides
    fun tracks(db: JourneyDatabase) = db.tracks()

    @Provides
    fun trackPoints(db: JourneyDatabase) = db.trackPoints()

    @Provides
    fun trackBatches(db: JourneyDatabase) = db.trackBatches()

    @Provides
    fun scanItems(db: JourneyDatabase) = db.scanItems()
}
