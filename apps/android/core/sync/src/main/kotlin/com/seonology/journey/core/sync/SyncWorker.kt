package com.seonology.journey.core.sync

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.OutOfQuotaPolicy
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.seonology.journey.core.database.AlbumDao
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.ReceiptUploadDao
import com.seonology.journey.core.database.ScanItemDao
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.TrackBatchDao
import com.seonology.journey.core.database.TrackPointDao
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.VisitBatchDao
import com.seonology.journey.core.network.ApiBase
import dagger.Binds
import dagger.BindsOptionalOf
import dagger.Module
import dagger.Provides
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import dagger.multibindings.IntoSet
import kotlinx.serialization.json.JsonObject
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import java.util.concurrent.TimeUnit
import javax.inject.Singleton

@HiltWorker
class SyncWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val engine: SyncEngine,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val outcome = engine.run()
        if (outcome is SyncOutcome.RetryIn) retry(applicationContext, outcome.millis)
        return Result.success()
    }

    companion object {
        private val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

        /** 저장 직후, 변경 신호를 받았을 때, 앱이 화면에 나올 때 부른다. */
        fun request(context: Context) {
            val work = OneTimeWorkRequestBuilder<SyncWorker>().setConstraints(online)
                .setExpedited(OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST).build()
            WorkManager.getInstance(context).enqueueUniqueWork("sync", ExistingWorkPolicy.APPEND_OR_REPLACE, work)
        }

        /** 다시 보낼 시각까지 기다리는 작업을 따로 둔다. Result.retry()를 쓰면 그동안 새로 저장한 변경도 함께 기다린다. */
        private fun retry(context: Context, millis: Long) {
            val work = OneTimeWorkRequestBuilder<SyncWorker>().setConstraints(online).setInitialDelay(millis, TimeUnit.MILLISECONDS).build()
            WorkManager.getInstance(context).enqueueUniqueWork("sync-retry", ExistingWorkPolicy.REPLACE, work)
        }

        /** 신호를 놓쳤을 때를 위한 6시간 간격 확인 */
        fun schedule(context: Context) {
            val work = PeriodicWorkRequestBuilder<SyncWorker>(6, TimeUnit.HOURS).setConstraints(online).build()
            WorkManager.getInstance(context).enqueueUniquePeriodicWork("sync-periodic", ExistingPeriodicWorkPolicy.KEEP, work)
        }
    }
}

@Module
@InstallIn(SingletonComponent::class)
abstract class SyncModule {
    @Binds
    @IntoSet
    abstract fun transactions(store: TransactionStore): EntityStore

    @Binds
    @IntoSet
    abstract fun trips(store: TripStore): EntityStore

    @Binds
    @IntoSet
    abstract fun tripDays(store: TripDayStore): EntityStore

    @Binds
    @IntoSet
    abstract fun planCards(store: PlanCardStore): EntityStore

    @Binds
    @IntoSet
    abstract fun checklists(store: ChecklistStore): EntityStore

    @Binds
    @IntoSet
    abstract fun checklistTemplates(store: ChecklistTemplateStore): EntityStore

    @Binds
    @IntoSet
    abstract fun media(store: MediaStore): EntityStore

    @Binds
    @IntoSet
    abstract fun userSettings(store: UserSettingsStore): EntityStore

    @Binds
    @IntoSet
    abstract fun notifications(store: NotificationStore): EntityStore

    @Binds
    @IntoSet
    abstract fun householdSettings(store: HouseholdSettingsStore): EntityStore

    @Binds
    @IntoSet
    abstract fun accounts(store: LedgerAccountStore): EntityStore

    @Binds
    @IntoSet
    abstract fun categories(store: CategoryStore): EntityStore

    @Binds
    @IntoSet
    abstract fun merchants(store: MerchantStore): EntityStore

    @Binds
    @IntoSet
    abstract fun categoryRules(store: CategoryRuleStore): EntityStore

    @Binds
    @IntoSet
    abstract fun budgets(store: BudgetStore): EntityStore

    @Binds
    @IntoSet
    abstract fun receiptScans(store: ReceiptScanStore): EntityStore

    @Binds
    @IntoSet
    abstract fun receipts(store: ReceiptStore): EntityStore

    @Binds
    @IntoSet
    abstract fun places(store: PlaceStore): EntityStore

    @Binds
    @IntoSet
    abstract fun placeProfiles(store: PlaceProfileStore): EntityStore

    @Binds
    @IntoSet
    abstract fun visits(store: VisitStore): EntityStore

    @Binds
    @IntoSet
    abstract fun visitDishes(store: VisitDishStore): EntityStore

    @Binds
    @IntoSet
    abstract fun wishPlaces(store: WishPlaceStore): EntityStore

    @Binds
    @IntoSet
    abstract fun privateZones(store: PrivateZoneStore): EntityStore

    @Binds
    @IntoSet
    abstract fun albums(store: AlbumStore): EntityStore

    @Binds
    @IntoSet
    abstract fun tracks(store: TrackStore): EntityStore

    /** `:core:notify`가 푸시 기기를 등록하면 제공한다. 없어도 실시간 연결은 된다. */
    @BindsOptionalOf
    abstract fun pushDevice(): PushDevice

    companion object {
        @Provides
        fun api(client: OkHttpClient, base: ApiBase, stores: Set<@JvmSuppressWildcards EntityStore>): SyncApi {
            val saved: suspend (String, String) -> JsonObject? = { entity, id -> stores.find { it.entity == entity }?.get(id) }
            return HttpSyncApi(client, base.url.toHttpUrl(), saved) { entity, id -> saved(entity, id)?.text("trip_id") }
        }

        @Provides
        @Singleton
        fun engine(
            transactor: Transactor,
            outbox: OutboxDao,
            sync: SyncDao,
            uploads: UploadDao,
            receipts: ReceiptUploadDao,
            visits: VisitBatchDao,
            albums: AlbumDao,
            trackPoints: TrackPointDao,
            trackBatches: TrackBatchDao,
            scans: ScanItemDao,
            api: SyncApi,
            stores: Set<@JvmSuppressWildcards EntityStore>,
        ) = SyncEngine(
            transactor, outbox, sync, api, stores,
            onRenamed = {
                if (it.entity == Entities.TRIP) {
                    uploads.moveTrip(it.temporary, it.id)
                    receipts.moveTrip(it.temporary, it.id)
                    visits.moveTrip(it.temporary, it.id)
                    albums.moveTrip(it.temporary, it.id)
                    trackPoints.moveTrip(it.temporary, it.id)
                    trackBatches.moveTrip(it.temporary, it.id)
                    scans.moveTrip(it.temporary, it.id)
                }
            },
        )

        @Provides
        fun trigger(@ApplicationContext context: Context) = SyncTrigger { SyncWorker.request(context) }
    }
}
