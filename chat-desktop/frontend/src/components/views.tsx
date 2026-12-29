import { later } from '../ui/later'
import { Loading } from './LoadStates'

export const Journal = later(() => import('./Journal'), <Loading />)
export const Inspector = later(() => import('./Inspector'), <Loading />)
export const UsagePanel = later(() => import('./UsagePanel'), <Loading />)
export const CameraPage = later(() => import('./CameraPage'))
export const Viewer = later(() => import('./Viewer'))
