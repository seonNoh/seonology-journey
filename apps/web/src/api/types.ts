import type { components } from './schema'

type S = components['schemas']

export type Trip = S['Trip']
export type TripDay = S['TripDay']
export type TripDetail = S['TripDetail']
export type TripCreateRequest = S['TripCreateRequest']
export type TripPatchRequest = S['TripPatchRequest']
export type PlanCard = S['PlanCard']
export type PlanCardCreateRequest = S['PlanCardCreateRequest']
export type PlanCardPatchRequest = S['PlanCardPatchRequest']
export type CardCategory = S['CardCategory']
export type CardStatus = S['CardStatus']
export type CardDetails = S['CardDetails']
export type ReorderItem = S['ReorderItem']
export type MediaItem = S['MediaItem']
export type Scene = S['Scene']
export type Expense = S['Expense']
export type ExpenseCreateRequest = S['ExpenseCreateRequest']
export type ExpenseTotals = S['ExpenseTotals']
export type Checklist = S['Checklist']
export type ChecklistGroup = S['ChecklistGroup']
export type Me = S['Me']
export type PartnerPresence = S['PartnerPresenceData']
export type LocationPresence = S['LocationPresenceData']
export type CalendarConnection = S['CalendarConnection']
export type CalendarListEntry = S['CalendarListEntry']
export type CalendarConnectRequest = S['CalendarConnectRequest']
export type CalendarPatchRequest = S['CalendarPatchRequest']
export type FailedJob = S['FailedJob']
export type PushDeviceRequest = S['PushDeviceRequest']
export type Station = S['Station']
export type TransitRoute = S['TransitRoute']
export type TransitSegment = S['TransitSegment']
export type TransitMode = S['TransitMode']
export type CountryCode = S['CountryCode']
export type Place = S['Place']
export type LodgingCandidate = S['LodgingCandidate']
export type VoucherDraft = S['VoucherDraft']
export type HereContext = S['HereContext']
export type DepartureContext = S['DepartureContext']
export type NearbyCard = S['NearbyCard']
export type WsEnvelope = S['WsEnvelope']
export type CardChangedData = S['CardChangedData']
export type MediaUpdatedData = S['MediaUpdatedData']
export type ContextAlertData = S['ContextAlertData']
export type Username = S['Username']
export type Coordinates = S['Coordinates']
export type SyncEntity = S['SyncEntity']
export type SyncChange = S['SyncChange']
export type SyncPage = S['SyncPage']
export type UserSettings = S['UserSettings']
export type UserSettingsPatch = S['UserSettingsPatch']
export type Notification = S['Notification']

/** `/ws/v1/sync`가 보내는 신호. OpenAPI에 정의가 없어 서버(`sync_hub.go`)의 형식을 옮겼다 */
export interface SyncWsMessage {
  type: 'sync.changed'
  data: { seq: number }
}

export type TransitDetails = S['TransitDetails']
export type LodgingDetails = S['LodgingDetails']
export type DiningDetails = S['DiningDetails']
export type ScheduleDetails = S['ScheduleDetails']
export type VisitCandidateDetails = S['VisitCandidateDetails']
export type EtcDetails = S['EtcDetails']

export const CATEGORIES: CardCategory[] = [
  'schedule',
  'transit',
  'lodging',
  'dining',
  'visit_candidate',
  'etc',
]
