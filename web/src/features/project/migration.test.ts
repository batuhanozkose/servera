import { describe, expect, it } from 'vitest'
import type { CanvasService, Cutover, CutoverPlan, Migration, MigrationCopy, MigrationEnv, ServiceState } from '@/lib/types'
import { about, canMoveBack, canSwitch, copyingNow, health, lastCopyTook, leftByHand, missing, othersLeft, pausesAtFirst, puttingBack, readMove, replaced, reviewed, startedEmpty, stepsOfAll, switchSteps, together, withOthers, withoutProxy } from './migration'

const service = (id: string, is: ServiceState['is'] = 'online', o: { doing?: ServiceState['doing']; lastFailed?: boolean; domains?: Array<[string, string]>; volumes?: string[] } = {}) =>
  ({
    service: { id, name: id },
    state: { is, doing: o.doing, lastFailed: o.lastFailed },
    domains: (o.domains ?? []).map(([hostname, state]) => ({ id: hostname, hostname, kind: 'custom', dns: { state } })),
    volumes: (o.volumes ?? []).map((mountPath) => ({ mountPath })),
  }) as unknown as CanvasService

const copy = (serviceId: string, state: MigrationCopy['state'] = 'done', o: Partial<MigrationCopy> = {}): MigrationCopy => ({
  serviceId,
  state,
  startedAt: '2026-12-22T10:00:00Z',
  finishedAt: state === 'running' ? undefined : '2026-12-22T10:02:00Z',
  counts: [],
  ...o,
})

const env = (o: Partial<MigrationEnv> = {}): MigrationEnv => ({
  sourceId: 'e',
  name: 'production',
  environmentId: 'env',
  services: [
    { sourceId: 'r1', serviceId: 'web', name: 'web', kind: 'app' },
    { sourceId: 'r2', serviceId: 'db', name: 'db', kind: 'database', engine: 'postgres' },
  ],
  copies: [],
  ...o,
})

const cutover = (state: Cutover['state'], o: Partial<Cutover> = {}): Cutover => ({ state, pause: true, startedAt: '2026-12-22T11:00:00Z', steps: [], domains: [], stopped: [], ...o })

const RAILWAY: Array<[string, string]> = [['shop.example.test', 'elsewhere']]
const HERE: Array<[string, string]> = [['shop.example.test', 'live']]
const at = (e: MigrationEnv, services: CanvasService[]) => {
  const m = readMove(e, services)
  return m && `${m.now.id} ${m.done}/${m.steps.length}${m.tone ? ` ${m.tone}` : ''}`
}

describe('the steps of a move', () => {
  const web = service('web', 'online', { domains: RAILWAY })
  const db = service('db')

  it('waits for the services to be known', () => {
    expect(readMove(env(), [])).toBeUndefined()
    expect(readMove(env(), [service('made-here')])).toBeUndefined()
  })

  it('stands at the first step that is not done', () => {
    expect(at(env(), [web, db])).toBe('data 1/5')
    expect(at(env({ copies: [copy('db', 'running')] }), [web, db])).toBe('data 1/5 warning')
    expect(at(env({ copies: [copy('db', 'failed')] }), [web, db])).toBe('data 1/5 danger')
    expect(at(env({ copies: [copy('db')] }), [service('web', 'none', { doing: 'building' }), db])).toBe('services 2/5 warning')
    expect(at(env({ copies: [copy('db')] }), [service('web', 'down'), db])).toBe('services 2/5 danger')
    expect(at(env({ copies: [copy('db')] }), [service('web', 'none'), db])).toBe('services 2/5')
    expect(at(env({ copies: [copy('db')] }), [web, db])).toBe('switch 3/5')
  })

  it('takes a service somebody stopped, and one that deploys while it serves, as they are', () => {
    expect(at(env({ copies: [copy('db')] }), [service('web', 'stopped', { domains: RAILWAY }), db])).toBe('switch 3/5')
    expect(at(env({ copies: [copy('db')] }), [service('web', 'online', { doing: 'building', domains: RAILWAY }), db])).toBe('switch 3/5')
  })

  it('stays at the switch while it acts and when it failed, whatever else is wrong', () => {
    const broken = [service('web', 'down', { domains: RAILWAY }), db]
    const copies = [copy('db', 'running')]
    expect(at(env({ copies, cutover: cutover('running') }), broken)).toBe('switch 3/5 warning')
    expect(at(env({ copies, cutover: cutover('failed') }), broken)).toBe('switch 3/5 danger')
    expect(at(env({ copies, cutover: cutover('moving-back') }), broken)).toBe('switch 3/5 warning')
    expect(readMove(env({ copies, cutover: cutover('moving-back') }), broken)?.now.title).toBe('Move back to Railway')
    // Back on Railway, the steps count again.
    expect(at(env({ copies, cutover: cutover('moved-back') }), broken)).toBe('data 1/5 warning')
  })

  it('is done with the switch once every domain is here, however that came about', () => {
    const copies = [copy('db')]
    expect(at(env({ copies, cutover: cutover('switched') }), [service('web', 'down', { domains: HERE }), db])).toBe('finish 4/5')
    expect(at(env({ copies }), [service('web', 'online', { domains: HERE }), db])).toBe('finish 4/5')
    const byHand = env({ copies, cutover: cutover('switched', { domains: [{ domainId: 'shop.example.test', hostname: 'shop.example.test', mode: 'manual', proxy: false, switched: false }] }) })
    expect(at(byHand, [web, db])).toBe('switch 3/5')
    expect(leftByHand(byHand, [web, db]).map((d) => d.hostname)).toEqual(['shop.example.test'])
    expect(at(byHand, [service('web', 'online', { domains: [['shop.example.test', 'ready']] }), db])).toBe('finish 4/5')
  })

  it('does not take the domains for here right after a Move Back', () => {
    const e = env({ copies: [copy('db')], cutover: cutover('moved-back', { finishedAt: '2026-12-22T11:10:00Z' }) })
    const here = [service('web', 'online', { domains: HERE }), db]
    expect(readMove(e, here, Date.parse('2026-12-22T11:10:03Z'))?.now.id).toBe('switch')
    expect(readMove(e, here, Date.parse('2026-12-22T11:20:00Z'))?.now.id).toBe('finish')
  })

  it('has only the steps there is something for', () => {
    const plain = env({ services: [{ sourceId: 'r1', serviceId: 'web', name: 'web', kind: 'app' }] })
    expect(readMove(plain, [service('web')])?.steps.map((s) => s.id)).toEqual(['import', 'services', 'finish'])
    expect(readMove(plain, [web])?.steps.map((s) => s.id)).toEqual(['import', 'services', 'switch', 'finish'])
    // Without a domain there is nothing to switch, only data to bring once more.
    expect(readMove(env({ copies: [copy('db')] }), [service('web'), db])?.now.title).toBe('Copy the data a last time')
  })

  it('says what counting both sides found', () => {
    const said = (counts: MigrationCopy['counts'], state?: Cutover['state']) =>
      readMove(env({ copies: [copy('db', 'done', { counts })], ...(state && { cutover: cutover(state) }) }), [web, db])?.steps.find((s) => s.id === 'data')?.result
    const when = '2026-12-22T10:02:00Z'
    const orders = (source: number, target: number) => ({ name: 'public.orders', source, target })
    expect(said([orders(1200, 1200), { name: 'carts', source: 1, target: 1 }])).toEqual({ text: 'Same as on Railway', detail: ['db: 1,201 rows in 2 tables'] })
    // Railway goes on writing, so a difference means nothing until its apps were switched.
    expect(said([orders(5, 3)])).toEqual({ at: when, detail: ['db: 3 rows in 1 table'] })
    expect(said([orders(5, 3)], 'switched')).toEqual({ text: 'orders differs', tone: 'warning', detail: ['orders: 5 on Railway, 3 here'] })
    expect(said(['a', 'b', 'c'].map((name) => ({ name, source: 1, target: 2 })), 'switched')?.text).toBe('a and 2 more differ')
    // Not counted there: nothing is claimed.
    expect(said([orders(-1, 3)])).toEqual({ at: when, detail: ['db: 3 rows in 1 table'] })
    expect(said([])).toEqual({ at: when, detail: [] })
    // The time is that of a copy, not of a failure.
    const failed = env({ copies: [copy('db', 'failed')], cutover: cutover('failed') })
    expect(readMove(failed, [web, db])?.steps.find((s) => s.id === 'data')?.result).toEqual({ at: undefined, detail: [] })
  })

  describe('from Dokploy', () => {
    const files = service('web', 'online', { volumes: ['/data/', '/uploads'] })
    const e = env({ services: [...env().services.slice(1), { sourceId: 'r1', serviceId: 'web', name: 'web', kind: 'app', volumes: ['/data', '/uploads'] }] })
    const NOW = Date.parse('2026-12-22T10:30:00Z')
    const command = { madeAt: '2026-12-22T10:20:00Z', expiresAt: '2026-12-22T11:20:00Z' }
    const read = (copies: MigrationCopy[], o: Partial<MigrationEnv> = {}, services = [files, db], now = NOW) => readMove({ ...e, copies, ...o }, services, now, 'dokploy')
    const how = (m: ReturnType<typeof read>) => m && `${m.now.id} ${m.tone} ${m.waiting ? 'waiting ' : ''}${m.data.map((d) => d.state).join()}`
    const all = [copy('db'), copy('web', 'done', { path: '/data' }), copy('web', 'done', { path: '/uploads' })]
    const orders = (source: number, target: number) => ({ counts: [{ name: 'public.orders', source, target }] })

    it('copies volumes too, and tells of differences right away', () => {
      const data = [copy('db', 'done', orders(5, 3)), all[1]]
      expect(read(data)?.now.id).toBe('data')
      expect(read([...data, copy('web', 'failed', { path: '/uploads' })])?.tone).toBe('danger')
      const whole = read([...data, all[2]])
      expect(whole?.steps.map((s) => s.id)).toEqual(['import', 'data', 'services', 'finish'])
      expect(whole?.steps[1].result).toEqual({ text: 'orders differs', tone: 'warning', detail: ['orders: 5 on Dokploy, 3 here'] })
    })

    it('needs no copy before the switch, which brings the data itself', () => {
      const led = service('web', 'online', { volumes: ['/data', '/uploads'], domains: RAILWAY })
      const ids = (copies: MigrationCopy[], o: Partial<MigrationEnv> = {}) => read(copies, o, [led, db])?.steps.map((s) => s.id)
      expect(ids([])).toEqual(['import', 'services', 'switch', 'finish'])
      expect(ids(all)).toEqual(['import', 'data', 'services', 'switch', 'finish'])
      // A command to copy first is out; that of a switch belongs to the switch.
      expect(ids([], { command })).toEqual(['import', 'data', 'services', 'switch', 'finish'])
      expect(ids([], { command, cutover: cutover('running') })).toEqual(['import', 'services', 'switch', 'finish'])
      // Nor is what a switch copies a step that was done before it.
      expect(ids([copy('db', 'running')], { command, cutover: cutover('running') })).toEqual(['import', 'services', 'switch', 'finish'])
      expect(ids(all, { cutover: cutover('running') })).toEqual(['import', 'services', 'switch', 'finish'])
      expect(ids(all, { cutover: cutover('failed') })).toEqual(['import', 'data', 'services', 'switch', 'finish'])
    })

    it('is not finished without its data, wherever the domains lead', () => {
      for (const state of ['live', 'ready', 'local']) {
        const led = [service('web', 'online', { volumes: ['/data', '/uploads'], domains: [['shop.example.test', state]] }), db]
        expect(how(read([], {}, led))).toBe('data undefined none,none,none')
        expect(read(all, {}, led)?.now.id).toBe('finish')
      }
      // Nor does it seem so while the map still has the domains here, right after a Move Back.
      const back = cutover('moved-back', { finishedAt: '2026-12-22T10:29:50Z' })
      expect(read([copy('db', 'failed')], { cutover: back }, [service('web', 'online', { domains: HERE }), db])?.now.id).toBe('switch')
    })

    it('counts on through a switch for whoever copied first', () => {
      const led = [service('web', 'online', { volumes: ['/data', '/uploads'], domains: RAILWAY }), db]
      const count = (copies: MigrationCopy[], c?: Cutover) => {
        const m = read(copies, { cutover: c }, led)!
        return `${m.now.id} ${m.done}/${m.steps.length}`
      }
      const again = [copy('db', 'running'), all[1], all[2]]
      expect(count(all)).toBe('switch 3/5')
      expect(count(again, cutover('running', { copied: true }))).toBe('switch 3/5')
      expect(count(all, cutover('switched', { copied: true }))).toBe('finish 4/5')
      expect(count(all, cutover('moving-back', { copied: true }))).toBe('switch 3/5')
    })

    it('after a switch that failed, follows a copy that a person makes', () => {
      const led = [service('web', 'down', { volumes: ['/data', '/uploads'], domains: RAILWAY }), db]
      const after = (copies: MigrationCopy[], o: Partial<MigrationEnv> = {}, c: Partial<Cutover> = {}) => read(copies, { cutover: cutover('failed', { startedAt: '2026-12-22T09:50:00Z', finishedAt: '2026-12-22T10:10:00Z', ...c }), ...o }, led)
      const its = copy('db', 'failed', { error: 'x' })
      const later = { startedAt: '2026-12-22T10:25:00Z', finishedAt: '2026-12-22T10:26:00Z' }
      // The copy that failed was the switch's own: that is told by the switch.
      expect(how(after([its]))).toBe('switch danger failed,none,none')
      expect(after([its])?.steps.map((s) => s.id)).toEqual(['import', 'services', 'switch', 'finish'])
      expect(how(after([its], {}, { cancelled: true }))).toBe('switch undefined failed,none,none')
      // Then somebody copies.
      expect(how(after([its], { command }))).toBe('data warning waiting none,none,none')
      expect(how(after([copy('db', 'running', { startedAt: later.startedAt })], { command }))).toBe('data warning waiting running,none,none')
      expect(how(after([copy('db', 'failed', later)]))).toBe('data danger failed,none,none')
      expect(how(after([copy('db', 'done', later)]))).toBe('data undefined done,none,none')
      expect(how(after([copy('db', 'done', later), all[1], all[2]]))).toBe('switch danger done,done,done')
    })

    it('says that it is the same only without a warning', () => {
      const result = (copies: MigrationCopy[]) => read(copies)?.steps[1].result
      const same = copy('db', 'done', orders(5, 5))
      expect(result([same, all[1], all[2]])?.text).toBe('Same as on Dokploy')
      const changed = copy('web', 'done', { path: '/data', warnings: ['/data: 2 of its files changed'] })
      expect(result([same, changed, all[2]])).toEqual({ text: '1 warning', tone: 'warning', detail: ['web: /data: 2 of its files changed'] })
      expect(result([copy('db', 'done', orders(5, 3)), changed, all[2]])).toMatchObject({ text: 'orders differs', detail: ['orders: 5 on Dokploy, 3 here', 'web: /data: 2 of its files changed'] })
    })

    it('waits for a command that is out, until it has sent everything or is too old', () => {
      expect(how(read([]))).toBe('data undefined none,none,none')
      expect(how(read([], { command }))).toBe('data warning waiting none,none,none')
      expect(how(read([], { command }, undefined, Date.parse(command.expiresAt)))).toBe('data undefined none,none,none')
      // Between two of them, and when all is copied again.
      expect(how(read([all[0]], { command }))).toBe('data warning waiting done,none,none')
      expect(how(read(all, { command }))).toBe('data warning waiting done,done,done')
      expect(read(all)?.now.id).toBe('finish')
    })

    it('waits anew for what failed before the command was made, or by its being made', () => {
      const failed = (finishedAt: string) => how(read([copy('db', 'failed', { finishedAt, error: 'x' })], { command }))
      expect(failed('2026-12-22T10:02:00Z')).toBe('data warning waiting none,none,none')
      expect(failed('2026-12-22T10:20:01Z')).toBe('data warning waiting none,none,none')
      expect(failed('2026-12-22T10:25:00Z')).toBe('data danger waiting failed,none,none')
    })

    it('makes a new command for everything that is not here, or for all of it', () => {
      const ids = (copies: MigrationCopy[]) => missing(read(copies)!.data).map((d) => d.id)
      expect(ids([copy('db', 'failed')])).toEqual(['db', 'web/data', 'web/uploads'])
      // A service is copied as a whole.
      expect(ids([all[0], all[1]])).toEqual(['web/data', 'web/uploads'])
      expect(ids([copy('db', 'running'), all[1], all[2]])).toEqual(['db'])
      expect(ids(all)).toEqual(['db', 'web/data', 'web/uploads'])
    })

    it('leaves out what was deleted here', () => {
      const failed = [copy('db', 'failed'), all[1], copy('web', 'failed', { path: '/uploads' })]
      expect(how(read(failed, {}, [service('web', 'online', { volumes: ['/data'] })]))).toBe('finish undefined done')
    })

    it('knows what an import before copies left empty', () => {
      const names = (o: Partial<MigrationEnv['services'][number]>, web = files) => startedEmpty(env({ services: env().services.map((s) => ({ ...s, engine: undefined, ...o })) }), [web, db]).map((s) => s.service.name)
      expect(names({})).toEqual(['web', 'db'])
      expect(names({}, service('web'))).toEqual(['db'])
      expect(names({ container: 'shop-a1b2c3' })).toEqual([])
    })
  })

  it('knows the domains whose proxy stayed off', () => {
    const at = (proxied: boolean) => ({ ...service('web'), domains: [{ id: 'd', hostname: 'shop.example.test', kind: 'custom', dns: { state: 'live' }, cloudflare: { created: [{ proxied }] } }] }) as unknown as CanvasService
    const switched = env({ cutover: cutover('switched', { steps: [{ id: 'proxy', title: '', state: 'failed' }], domains: [{ domainId: 'd', hostname: 'shop.example.test', mode: 'cloudflare', proxy: true, switched: true }] }) })
    expect(withoutProxy(switched, [at(false)]).map((d) => d.hostname)).toEqual(['shop.example.test'])
    // The map is read a little later than the move, so its word alone is not enough.
    expect(withoutProxy(env({ cutover: { ...switched.cutover!, steps: [] } }), [at(false)])).toEqual([])
    expect(withoutProxy(switched, [at(true)])).toEqual([])
    expect(withoutProxy(env(), [at(false)])).toEqual([])
  })

  it('names what needs a look, apart from what is on its way', () => {
    const all = [service('web', 'none'), service('db', 'none', { doing: 'deploying' })]
    expect(health(env(), all)).toEqual({ all: 2, well: 0, busy: true, broken: false, problems: [{ id: 'web', name: 'web' }] })
  })

  it('follows a copy made after a switch from Railway failed, too', () => {
    const e = (state: MigrationCopy['state'], startedAt: string) => at(env({ copies: [copy('db', state, { startedAt })], cutover: cutover('failed', { finishedAt: '2026-12-22T11:10:00Z' }) }), [web, db])
    expect(e('failed', '2026-12-22T11:05:00Z')).toBe('switch 3/5 danger')
    expect(e('running', '2026-12-22T11:20:00Z')).toBe('data 1/5 warning')
    expect(e('failed', '2026-12-22T11:20:00Z')).toBe('data 1/5 danger')
    expect(e('done', '2026-12-22T11:20:00Z')).toBe('switch 3/5 danger')
  })

  it('is not alarmed by a switch that a person cancelled', () => {
    const e = (o: Partial<Cutover>) => at(env({ copies: [copy('db')], cutover: cutover('failed', o) }), [web, db])
    expect(e({})).toBe('switch 3/5 danger')
    expect(e({ cancelled: true })).toBe('switch 3/5')
  })

  it('knows when a switch undoes what it did', () => {
    const step = (id: string, state: 'done' | 'failed') => ({ id, title: '', state })
    expect(puttingBack(cutover('running', { steps: [step('copy', 'failed')] }))).toBe(true)
    expect(puttingBack(cutover('running', { steps: [step('copy', 'done'), step('proxy', 'failed')] }))).toBe(false)
    expect(puttingBack(cutover('failed', { steps: [step('copy', 'failed')] }))).toBe(false)
    // From the moment of cancelling, before its step has ended.
    expect(puttingBack(cutover('running', { cancelled: true }))).toBe(true)
    expect(puttingBack(cutover('failed', { cancelled: true }))).toBe(false)
  })

  it('names what a switch copies right now', () => {
    const files = env({ services: [...env().services, { sourceId: 'r3', serviceId: 'cms', name: 'cms', kind: 'app', volumes: ['/uploads'] }] })
    expect(copyingNow({ ...files, copies: [copy('db'), copy('cms', 'running', { path: '/uploads' })] })).toEqual(['cms /uploads'])
    expect(copyingNow({ ...files, copies: [copy('db')] })).toEqual([])
  })

  it('can go back while something of the switch still stands', () => {
    const d = { domainId: 'd', hostname: 'h', mode: 'cloudflare' as const, proxy: false }
    expect(canMoveBack(undefined)).toBe(false)
    expect(canMoveBack(cutover('switched', { domains: [{ ...d, switched: true }] }))).toBe(true)
    expect(canMoveBack(cutover('failed', { stopped: ['x'] }))).toBe(true)
    expect(canMoveBack(cutover('failed', { domains: [{ ...d, switched: false }] }))).toBe(false)
    expect(canMoveBack(cutover('running', { stopped: ['x'] }))).toBe(false)
  })
})

describe('a move of several environments', () => {
  const copies = [copy('db')]
  const domain = (state: string): Array<[string, string]> => [['dev.example.test', state]]
  const dev = (o: Partial<MigrationEnv> = {}) => env({ environmentId: 'dev', name: 'development', copies, ...o })
  const move = (...environments: MigrationEnv[]) => ({ source: 'railway', environments }) as unknown as Migration
  const prod = env({ copies, cutover: cutover('switched') })
  const here = (web: Array<[string, string]>, is: ServiceState['is'] = 'online') => [{ id: 'env', name: 'production', services: [service('web', 'online', { domains: HERE }), service('db')] }, { id: 'dev', name: 'dev', services: [service('web', is, { domains: web }), service('db')] }]
  const left = (o: Partial<MigrationEnv> = {}, web = domain('elsewhere')) => othersLeft(move(prod, dev(o)), 'env', here(web))
  const steps = (others: ReturnType<typeof left>, e = prod) => {
    const m = withOthers(readMove(e, here([])[0].services)!, others)
    return `${m.now.title} ${m.done}/${m.steps.length}${m.tone ? ` ${m.tone}` : ''}`
  }

  it('is not at its end while another environment still leads away', () => {
    expect(steps(left())).toBe('Switch dev 4/6')
    expect(steps([...left(), ...left()])).toBe('Switch the other environments 4/6')
    expect(steps(left({ cutover: cutover('running') }))).toBe('Switch dev 4/6 warning')
    expect(steps(left({ cutover: cutover('failed') }))).toBe('Switch dev 4/6 danger')
    expect(steps(left({ cutover: cutover('switched') }, domain('live')))).toBe('Finish the move 4/5')
    // Before that, the one in view has its own steps.
    expect(steps(left(), env({ copies: [] }))).toBe('Copy the data 1/5')
  })

  it('leaves out what is here already, however that came about, and what is gone', () => {
    expect(left({}, domain('live'))).toEqual([])
    expect(othersLeft(move(prod, dev()), 'env', here([]).slice(0, 1))).toEqual([])
    expect(left()[0]).toMatchObject({ name: 'dev', state: 'left', leads: true, elsewhere: ['dev.example.test'], unwell: [] })
    expect(othersLeft(move(prod, dev()), 'env', here(domain('elsewhere'), 'down'))[0].unwell).toEqual(['web'])
  })

  it('waits for records that a person changes', () => {
    const byHand = cutover('switched', { domains: [{ domainId: 'dev.example.test', hostname: 'dev.example.test', mode: 'manual', proxy: false, switched: false }] })
    expect(left({ cutover: byHand })[0].state).toBe('records')
    expect(left({ cutover: byHand }, domain('live'))).toEqual([])
  })

  it('switches only what does not run, is done or left something behind', () => {
    const can = (co?: Cutover) => canSwitch(env({ cutover: co }))
    expect([can(), can(cutover('moved-back')), can(cutover('failed'))]).toEqual([true, true, true])
    expect([can(cutover('running')), can(cutover('switched')), can(cutover('moving-back')), can(cutover('failed', { stopped: ['d'] }))]).toEqual([false, false, false, false])
  })
})

describe('the command that is out', () => {
  const made = { madeAt: '2026-12-22T10:20:00.5Z' }
  const out = (madeAt?: string) => ({ command: madeAt && { madeAt, expiresAt: '2026-12-22T11:45:00Z' } }) as MigrationEnv

  it('is the same one when it lasts longer', () => expect(replaced(made, out(made.madeAt))).toBe(false))
  it('is another once a newer was made', () => expect(replaced(made, out('2026-12-22T10:20:05Z'))).toBe(true))
  it('has not been replaced when all of it is here', () => expect(replaced(made, out())).toBe(false))
})

describe('the plan of a switch', () => {
  const domain = (hostname: string, mode: 'cloudflare' | 'manual' | 'here', proxy = false) =>
    ({ domainId: hostname, hostname, service: 'web', state: 'elsewhere', mode, proxy, ...(mode === 'cloudflare' && { plan: { hash: `#${hostname}`, done: false, zone: 'example.test', changes: [] } }) }) as CutoverPlan['domains'][number]
  const plan = (o: Partial<CutoverPlan> = {}): CutoverPlan => ({ environment: 'production', source: 'railway', hasToken: true, copied: false, apps: ['web'], databases: ['db'], domains: [domain('a', 'cloudflare')], ...o })
  const steps = (p: CutoverPlan, pause = true, took?: number) => switchSteps(p, pause, took).map((s) => [s.id, s.note ?? s.domains?.map((d) => d.hostname).join()])

  it('from Dokploy needs one command, or none once the data is here', () => {
    const p = plan({ source: 'dokploy', databases: ['db', 'web /data'] })
    expect(switchSteps(p, true, 1000).map((s) => s.title)).toEqual(['Run one command on Dokploy’s server', 'Pause the apps on Dokploy', 'Copy the data', 'Point the domains here', 'Wait for the certificates'])
    const without = switchSteps({ ...p, copied: true }, true, 1000, false)
    expect(without.map((s) => s.id)).toEqual(['pause', 'copy', 'dns', 'certificate'])
    // What is turned off keeps its name.
    expect(without[1].title).toBe(switchSteps({ ...p, copied: true }, true, 1000)[2].title)
    expect(without[1].note).toBe('What was written on Dokploy since the last copy stays there')
  })

  it('lists what happens, in order, each domain once', () => {
    expect(steps(plan({ domains: [domain('a', 'cloudflare', true), domain('b', 'cloudflare'), domain('c', 'manual'), domain('d', 'here')] }), false)).toEqual([
      ['pause', 'No downtime, but what is written there meanwhile is left behind'],
      ['copy', 'db, with a backup of what is here first'],
      ['dns', 'a,b'],
      ['certificate', undefined],
      ['proxy', 'a'],
      ['hand', 'c'],
    ])
  })

  it('says how long the apps are down, as far as the last copy tells', () => {
    const [pause] = switchSteps(plan(), true, 11 * 60_000)
    expect(pause.note).toBe('Down for about 12 minutes, so that nothing written there is lost')
    expect(switchSteps(plan(), true, undefined)[0].note).toBe('Down for about 2 minutes, so that nothing written there is lost')
    expect(switchSteps(plan({ databases: [] }), true, undefined)[0].note).toBe('Down for about a minute')
    // From Dokploy only a copy of everything tells.
    const dokploy = (copied: boolean, took?: number) => switchSteps(plan({ source: 'dokploy', copied }), true, took)[1].note
    expect(dokploy(true, 11 * 60_000)).toBe('Down for about 12 minutes, so that nothing written there is lost')
    expect(dokploy(false, 5000)).toBe('Down for as long as the copy takes, so that nothing written there is lost')
    expect(dokploy(false)).toBe('Down for as long as the copy takes, so that nothing written there is lost')
    expect(switchSteps(plan({ databases: [] }), false, undefined)[0].note).toBe('No downtime')
    expect(switchSteps(plan({ domains: [domain('c', 'manual')] }), true, 1000)[0].note).toBe('Down until you have changed the records below')
  })

  it('names what Dokploy cannot stop, but only where the apps are paused', () => {
    const p = plan({ source: 'dokploy', apps: ['web', 'agent'], global: ['agent'] })
    expect(switchSteps(p, true, 1000)[1].note).toBe('agent ran in the Swarm mode Global, which Dokploy cannot stop. Set it to Replicated there, remove its service with docker service rm and deploy again first')
    expect(switchSteps(p, false, 1000)[1].note).toBe('No downtime, but what is written there meanwhile is left behind')
  })

  it('pauses at first only where that saves data and nobody has to act meanwhile', () => {
    expect(pausesAtFirst(plan())).toBe(true)
    expect(pausesAtFirst(plan({ databases: [] }))).toBe(false)
    expect(pausesAtFirst(plan(), false)).toBe(false) // the last copy is turned off
    expect(pausesAtFirst(plan({ domains: [domain('c', 'manual')] }))).toBe(false)
  })

  it('has nothing to pause without apps, and nothing to say of domains that are here', () => {
    expect(steps(plan({ apps: [], domains: [domain('d', 'here')] }))).toEqual([['copy', 'db, with a backup of what is here first']])
    expect(steps(plan({ apps: [], databases: [], domains: [domain('c', 'manual')] }))).toEqual([['hand', 'c']])
  })

  it('is one plan for several environments', () => {
    const both = together([plan(), plan({ environment: 'development', apps: ['web', 'worker'], domains: [domain('dev.a', 'cloudflare', true)] })])!
    expect(steps(both).map(([id]) => id)).toEqual(['pause', 'copy', 'dns', 'certificate', 'proxy'])
    expect(both.apps).toEqual(['web', 'worker'])
    expect(steps(both)[2]).toEqual(['dns', 'a,dev.a'])
    expect(together([])).toBeUndefined()
  })

  it('says which of several environments it pauses', () => {
    const note = (...parts: Parameters<typeof stepsOfAll>[0]) => stepsOfAll(parts, undefined).find((s) => s.id === 'pause')?.note
    const [production, staging] = [plan(), plan({ databases: [] })]
    expect(note({ name: 'production', plan: production, pause: true }, { name: 'staging', plan: production, pause: true })).toBe('Down for about 2 minutes, so that nothing written there is lost')
    expect(note({ name: 'production', plan: production, pause: true }, { name: 'staging', plan: staging, pause: false })).toBe('Only production: down for about 2 minutes, so that nothing written there is lost')
    expect(note({ name: 'production', plan: production, pause: true }, { name: 'staging', plan: plan({ domains: [domain('c', 'manual')] }), pause: false })).toBe(
      'Only production: down for about 2 minutes, so that nothing written there is lost. What is written in staging meanwhile is left behind',
    )
    expect(stepsOfAll([], undefined)).toEqual([])
  })

  it('sends back the records that were reviewed', () => {
    expect(reviewed(plan({ domains: [domain('a', 'cloudflare'), domain('c', 'manual')] }))).toEqual({ a: '#a' })
  })

  it('knows how long the slowest database took', () => {
    expect(lastCopyTook(env({ copies: [copy('db'), copy('x', 'failed', { finishedAt: '2026-12-22T12:00:00Z' })] }))).toBe(120_000)
    expect(lastCopyTook(env())).toBeUndefined()
    expect([1000, 90_000, 89 * 60_000, 170 * 60_000].map(about)).toEqual(['about a minute', 'about 2 minutes', 'about 89 minutes', 'about 3 hours'])
  })
})
