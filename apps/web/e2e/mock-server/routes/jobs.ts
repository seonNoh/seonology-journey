import { notFound, page, route, trip } from '../http'
import { store } from '../store'

route('GET', '/api/v1/trips/{tripId}/jobs/failed', 'listFailedJobs', (c) => {
  trip(c.params.tripId!)
  return page(store.failedJobs.get(c.params.tripId!) ?? [], c.query)
})

route('POST', '/api/v1/trips/{tripId}/jobs/{jobId}/retry', 'retryFailedJob', (c) => {
  trip(c.params.tripId!)
  const list = store.failedJobs.get(c.params.tripId!) ?? []
  const i = list.findIndex((j) => j.id === c.params.jobId)
  if (i < 0) throw notFound('작업')
  list.splice(i, 1)
  store.retriedJobs.push(c.params.jobId!)
  return { status: 202 }
})
