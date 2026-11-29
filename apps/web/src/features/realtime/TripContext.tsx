import { createContext, useContext } from 'react'
import type { Trip, TripDay } from '@/api/types'
import type { RoomState } from './useTripRoom'

export interface TripCtx {
  tripId: string
  trip: Trip
  days: TripDay[]
  room: RoomState
}

export const TripContext = createContext<TripCtx | null>(null)

export function useTripCtx(): TripCtx {
  const v = useContext(TripContext)
  if (!v) throw new Error('TripContext missing')
  return v
}
