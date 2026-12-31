package com.seonology.journey.widget

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.collectAsState
import androidx.compose.ui.unit.dp
import androidx.glance.GlanceId
import androidx.glance.GlanceModifier
import androidx.glance.GlanceTheme
import androidx.glance.LocalContext
import androidx.glance.appwidget.GlanceAppWidget
import androidx.glance.appwidget.GlanceAppWidgetReceiver
import androidx.glance.appwidget.provideContent
import androidx.glance.background
import androidx.glance.layout.Column
import androidx.glance.layout.fillMaxSize
import androidx.glance.layout.padding
import androidx.glance.text.Text
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.designsystem.R
import com.seonology.journey.core.designsystem.format
import com.seonology.journey.core.model.Money
import dagger.hilt.EntryPoint
import dagger.hilt.InstallIn
import dagger.hilt.android.EntryPointAccessors
import dagger.hilt.components.SingletonComponent
import java.time.YearMonth

class TodayWidget : GlanceAppWidget() {
    @EntryPoint
    @InstallIn(SingletonComponent::class)
    interface Dependencies {
        fun transactions(): TransactionDao
    }

    override suspend fun provideGlance(context: Context, id: GlanceId) {
        val month = YearMonth.now()
        val spent = EntryPointAccessors.fromApplication(context, Dependencies::class.java).transactions()
            .observeSpent(month.atDay(1).toString(), month.atEndOfMonth().toString())
        provideContent {
            val total by spent.collectAsState(0L)
            GlanceTheme {
                Column(GlanceModifier.fillMaxSize().background(GlanceTheme.colors.widgetBackground).padding(16.dp)) {
                    Text(LocalContext.current.getString(R.string.spent_this_month))
                    Text(Money(total, "JPY").format())
                }
            }
        }
    }
}

class TodayWidgetReceiver : GlanceAppWidgetReceiver() {
    override val glanceAppWidget = TodayWidget()
}
