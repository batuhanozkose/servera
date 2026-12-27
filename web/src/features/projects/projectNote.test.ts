import { describe, expect, it } from 'vitest'
import type { ProjectListItem } from '@/lib/types'
import { projectNote } from './projectNote'

type Env = NonNullable<ProjectListItem['environments']>[number]
const env = (o: Partial<Env> = {}): Env => ({ id: 'p', name: 'production', services: 3, running: 3, deploying: 0, failing: 0, lastFailed: 0, ...o })
const service = (name: string, status = 'active', is = 'online') => ({ id: name, name, status, state: { is } }) as unknown as NonNullable<ProjectListItem['preview']>[number]
const note = (environments: Env[], preview = [service('api'), service('web'), service('db')]) => projectNote({ environments, preview })

describe('how a project is', () => {
  it('has no words when all of it is well, or nothing was meant to run', () => {
    expect(note([env()])).toEqual({ tone: 'success', label: 'Online', whole: 'Online' })
    expect(note([env({ running: 0 })])).toEqual({ tone: 'neutral', label: 'Stopped', whole: 'Stopped' })
    expect(note([env({ running: 0 })], [service('api', '', 'none')])).toEqual({ tone: 'neutral', label: 'Not deployed', whole: 'Not deployed' })
    expect(note([env({ services: 0, running: 0 })], [])).toEqual({ tone: 'neutral', label: 'Empty', whole: 'Empty' })
  })

  it('says trouble in a word, and which service it is where there is room', () => {
    expect(note([env({ running: 2, failing: 1 })], [service('api', 'crashed', 'down'), service('db')])).toMatchObject({ tone: 'danger', text: 'Down', whole: 'api is down' })
    expect(note([env({ running: 1, failing: 2 })])).toMatchObject({ text: 'Down', whole: '2 are down' })
    expect(note([env({ deploying: 1 })], [service('cms', 'building')])).toMatchObject({ tone: 'warning', busy: true, text: 'Deploying', whole: 'cms is deploying' })
  })

  it('names an environment the card does not draw, and leaves its services unnamed', () => {
    const staging = env({ id: 's', name: 'staging', running: 2, failing: 1 })
    expect(note([env(), staging], [service('api', 'crashed', 'down')])).toMatchObject({ text: 'Down in staging', whole: '1 service is down in staging' })
  })

  it('takes production as the one that is drawn, also when another is older', () => {
    const staging = env({ id: 's', name: 'staging', running: 2, failing: 1 })
    expect(note([staging, env()], [service('api')])).toMatchObject({ text: 'Down in staging' })
    expect(note([env({ id: 's', name: 'staging', running: 1 }), env()])).toMatchObject({ tone: 'success' })
  })

  it('is not green while a part of it does not run', () => {
    expect(note([env({ running: 2 })])).toMatchObject({ tone: 'neutral', text: '2 of 3 online' })
    expect(note([env({ running: 2 })], [service('api', 'active', 'unknown')])).toMatchObject({ tone: 'neutral', text: 'Cannot reach', whole: 'Cannot reach, 2 of 3 online' })
  })

  it('names no service that the card leaves out', () => {
    const away = { ...service('worker', 'failed', 'down'), elsewhere: true }
    expect(note([env({ failing: 1, running: 2 })], [service('api', 'failed', 'down'), away])).toMatchObject({ whole: 'api is down' })
  })

  it('does not count the preview of a pull request', () => {
    expect(note([env(), env({ id: 'pr', name: 'pr-12', preview: true, running: 0, failing: 3 })])).toMatchObject({ tone: 'success' })
  })
})
