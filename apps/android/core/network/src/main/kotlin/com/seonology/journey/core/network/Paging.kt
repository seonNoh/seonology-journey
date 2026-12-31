package com.seonology.journey.core.network

import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import okhttp3.Interceptor
import okhttp3.Response
import java.io.IOException

/** 목록 요청 한 번에 받을 수 있는 최대 건수. 넘기면 서버가 400을 돌려준다. */
const val PAGE_LIMIT = 100

/** 변경 목록(`sync/changes`)만 상한이 다르다. */
const val SYNC_PAGE_LIMIT = 500

class PageLimitException(limit: String, max: Int) : IOException("limit=$limit, 1~$max")

/** 상한을 넘는 `limit`은 서버에 보내지 않고 바로 실패시킨다. */
class PageLimitInterceptor(private val base: ApiBase) : Interceptor {
    override fun intercept(chain: Interceptor.Chain): Response {
        val url = chain.request().url
        val limit = url.queryParameter("limit")
        if (limit != null && url.toString().startsWith(base.url)) {
            val max = if (url.encodedPath.endsWith("/sync/changes")) SYNC_PAGE_LIMIT else PAGE_LIMIT
            if (limit.toIntOrNull()?.let { it in 1..max } != true) throw PageLimitException(limit, max)
        }
        return chain.proceed(chain.request())
    }
}

/**
 * 마지막 쪽까지 차례로 읽는다.
 *
 * `pages({ it.nextCursor }) { api.listMedia(tripId = id, cursor = it) }`
 */
fun <P> pages(next: (P) -> String?, load: suspend (cursor: String?) -> P): Flow<P> = flow {
    var cursor: String? = null
    do {
        val page = load(cursor)
        emit(page)
        val following = next(page)
        if (following != null && following == cursor) throw IOException("같은 커서가 반복됨")
        cursor = following
    } while (cursor != null)
}
