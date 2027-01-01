package com.seonology.journey.core.location

import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

@Module
@InstallIn(SingletonComponent::class)
abstract class LocationModule {
    @Binds
    abstract fun access(access: AndroidLocationAccess): LocationAccess

    @Binds
    abstract fun location(location: PlayCurrentLocation): CurrentLocation

    @Binds
    abstract fun here(source: ApiHereSource): HereSource

    @Binds
    abstract fun fences(source: ApiFenceSource): FenceSource

    @Binds
    abstract fun geofences(registrar: PlayGeofenceRegistrar): GeofenceRegistrar

    @Binds
    abstract fun checks(checks: WorkDepartureChecks): DepartureChecks

    @Binds
    abstract fun daily(daily: WorkDailyRefresh): DailyRefresh

    @Binds
    abstract fun visits(visits: SyncVisitSink): VisitSink
}
