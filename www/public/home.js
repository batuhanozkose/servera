// The home page. A living map: a shop, its database and a standby on three servers, and the ways to
// break it that home.html lists. Then a line of seconds to go back on, and at the foot the same
// parts, waiting for a server of the reader's own. Every answer is what Servera does. The pictures
// stand in home.html and home.css with all their sizes; this file moves them.
(() => {
  const stage = document.getElementById('stage'), yard = document.getElementById('yard');
  if (!stage.animate) return;
  const $ = (s, r = stage) => r.querySelector(s);
  const calm = matchMedia('(prefers-reduced-motion: reduce)');
  const OUT = 'cubic-bezier(.22,1,.36,1)';
  // The page's own language: www/build.py puts what www/src/words/ says for each of these sentences into
  // the page. A headline comes in two halves, with a | between them.
  const words = JSON.parse(document.getElementById('words')?.textContent ?? '{}');
  const tr = (text, values = {}) => (words[text] ?? text).replace(/\{(\w+)\}/g, (_, key) => values[key]);
  const BETWEEN = /^(zh|ja)/.test(document.documentElement.lang) ? '' : ' ';
  const NAME = { p: 'paris', s: 'frankfurt', b: 'helsinki' };
  const KEYS = ['p', 's', 'b'];
  // Servera itself runs on helsinki. While that one is gone the apps go on, and nothing is decided.
  const HOST = 'b';
  const svg = (tag, attrs, into) => {
    const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
    if (tag === 'svg') el.setAttribute('aria-hidden', 'true');
    for (const k in attrs) el.setAttribute(k, attrs[k]);
    return into ? into.appendChild(el) : el;
  };
  const f1 = (v) => v.toFixed(1);

  // --- a scene: its sizes, from the stylesheet ---------------------------------------------------

  class Scene {
    constructor(el, keys) { Object.assign(this, { el, keys, pane: {}, pill: {} }); }
    measure() {
      const c = getComputedStyle(this.el), n = (k) => parseFloat(c.getPropertyValue(`--${k}`)) || 0;
      for (const k of ['W', 'H', 'top', 'pad', 'card', 'drop', 'gap', 'push', 'sky', 'plug', 'rise']) this[k] = n(k);
      for (const k of this.keys) this.pane[k] = { x: n(`${k}x`), y: n(`${k}y`), w: n(`${k}w`), h: n(`${k}h`) };
      this.pill = { x: n('lx'), y: n('ly'), w: n('lw'), h: n('lh') };
      this.u = this.el.getBoundingClientRect().width / this.W;
    }
    spot(e) { const b = this.el.getBoundingClientRect(); return { x: (e.clientX - b.left) / this.u, y: (e.clientY - b.top) / this.u }; }
  }
  const G = new Scene(stage, KEYS), Y = new Scene(yard, ['s']);

  // --- springs ----------------------------------------------------------------------------------

  const springs = [];
  const spring = (v, k = 190, c = 25) => {
    const s = { v, to: v, s: 0, k, c, set(x) { s.v = s.to = x; s.s = 0; wake(); }, go(x) { s.to = x; if (calm.matches) { s.v = x; s.s = 0; } wake(); } };
    springs.push(s);
    return s;
  };

  // A card: where it stands comes from the stylesheet, these are the ways it leaves that place.
  const thing = (el, pane, slot = 0) => ({ el, card: $('.card', el), pane, slot, x: spring(0), y: spring(0), r: spring(0, 170, 17), z: spring(1, 260, 24), o: spring(1, 260, 34), fall: null });
  const unit = { p: thing($('.unit.p'), 'p'), b: thing($('.unit.b'), 'b') };
  const shop = thing($('.unit.s'), 's'), next = thing($('.unit.next'), 's', 1);
  const things = [unit.p, unit.b, shop, next];
  const agent = { el: $('.agent'), tag: $('.agent span'), x: spring(0, 90, 15), y: spring(0, 90, 17), o: spring(0, 260, 34) };
  const pane = Object.fromEntries(KEYS.map((k) => [k, { el: $(`.pane.${k}`), more: $(`.pane.${k} i`), place: $(`.place.${k}`), dy: spring(0, 170, 26), grow: spring(0, 170, 26) }]));

  const slotY = (k, slot) => (slot ? G.card + (k === 's' ? 0 : G.drop) + G.gap : 0);
  const rect = (t) => {
    const p = G.pane[t.pane];
    return { x: p.x + G.pad + t.x.v, y: p.y + G.top + pane[t.pane].dy.v + slotY(t.pane, t.slot) + t.y.v, w: p.w - 2 * G.pad, h: G.card };
  };
  // Stands a card in a pane, in its first or its second place.
  const stand = (t, k, slot) => {
    t.pane = k;
    t.slot = slot;
    for (const v of ['x', 'y', 'w', 'h']) t.el.style.setProperty(`--${v}`, `var(--${k}${v})`);
    t.el.style.marginTop = `calc(var(--u)*${slotY(k, slot)})`;
  };

  // --- lines between services, as the dashboard draws them ---------------------------------------

  const route = (s, t, round = 14) => {
    const sx0 = s.x + s.w / 2, sy0 = s.y + s.h / 2, tx0 = t.x + t.w / 2, ty0 = t.y + t.h / 2;
    if (Math.abs(tx0 - sx0) - (s.w + t.w) / 2 >= Math.abs(ty0 - sy0) - (s.h + t.h) / 2) {
      const d = tx0 >= sx0 ? 1 : -1, sx = d > 0 ? s.x + s.w + 4 : s.x - 4, tx = d > 0 ? t.x : t.x + t.w, ex = tx - 7 * d;
      const tip = `M${tx} ${ty0}L${ex} ${ty0 - 4.5}V${ty0 + 4.5}Z`, m = (sx + tx) / 2, v = Math.sign(ty0 - sy0);
      const r = Math.min(round, Math.abs(m - sx), Math.abs(ty0 - sy0) / 2);
      return [r < 0.5 ? `M${sx} ${sy0}H${ex}` : `M${sx} ${sy0}H${m - r * d}Q${m} ${sy0} ${m} ${sy0 + r * v}V${ty0 - r * v}Q${m} ${ty0} ${m + r * d} ${ty0}H${ex}`, tip];
    }
    // One above the other: straight down where they overlap.
    const x = (Math.max(s.x, t.x) + Math.min(s.x + s.w, t.x + t.w)) / 2, d = ty0 >= sy0 ? 1 : -1;
    const sy = d > 0 ? s.y + s.h + 4 : s.y - 4, ty = d > 0 ? t.y : t.y + t.h, ey = ty - 7 * d;
    return [`M${x} ${sy}V${ey}`, `M${x} ${ty}L${x - 4.5} ${ey}H${x + 4.5}Z`];
  };

  const back = svg('svg', { class: 'lines back' }), front = svg('svg', { class: 'lines' });
  stage.append(back, front);
  const pair = svg('path', {}, back), uses = svg('path', {}, front), tip = svg('path', { class: 'tip' }, front);
  // Where the shop's line ends: 0 at paris, 1 at helsinki. Between them it swings, as a switch does.
  const aim = spring(0, 60, 14);
  const target = () => {
    const at = (k) => { const p = G.pane[k]; return { x: p.x + G.pad, y: p.y + G.top + pane[k].dy.v, w: p.w - 2 * G.pad, h: G.card }; };
    const a = at('p'), b = at('b'), q = aim.v;
    return { ...a, x: a.x + (b.x - a.x) * q, y: a.y + (b.y - a.y) * q + Math.sin(Math.PI * Math.min(1, Math.max(0, q))) * 130 };
  };

  // --- cables -----------------------------------------------------------------------------------
  // Plugged in, a cable rests on a drawn curve and swings about it. Pulled, it is a rope: points
  // with weight, held at a distance from each other, that lie on the pill or on the floor.

  const N = 16, HEAD = 0, TAIL = 1, PLUG = 34;

  // The resting curve (www/build.py draws the same one for a page without this script): out a
  // little and round into the pill's end where the server stands beside it, else down in an S, as
  // the road of the mark.
  const lie = (h, r, size, flip, under) => {
    const y = h.y + PLUG * size, line = [], low = Math.max(y, under), d = r.y - low, a = Math.min(50, d * 0.36) * flip;
    for (let i = 0; i <= 96; i++) {
      const t = i / 96, o = h.x + r.side * 60, q = Math.PI * t;
      if (r.side && t < 0.5) line.push([h.x + r.side * 30 * (1 - Math.cos(2 * q)), y + d * 1.2 * t]);
      else if (r.side) line.push([o + (r.x - o) * (1 - Math.sin(q)), y + d * (0.6 - 0.4 * Math.cos(q))]);
      else line.push([h.x + (r.x - h.x) * t - a * Math.sin(2 * Math.PI * t) * Math.sin(Math.PI * t) * (0.85 + 0.3 * t), low + d * t]);
    }
    if (low > y) line.unshift([h.x, y]);
    return line;
  };
  // n points at even distances along a line, and its length.
  const even = (line, n) => {
    let l = 0, i = 0;
    const at = line.map((q, j) => (l += j ? Math.hypot(q[0] - line[j - 1][0], q[1] - line[j - 1][1]) : 0));
    return [Array.from({ length: n }, (_, k) => {
      const want = (l * k) / (n - 1);
      while (i < line.length - 2 && at[i + 1] < want) i++;
      const q = (want - at[i]) / (at[i + 1] - at[i] || 1), a = line[i], b = line[i + 1];
      return { x: a[0] + (b[0] - a[0]) * q, y: a[1] + (b[1] - a[1]) * q };
    }), l];
  };
  // One line through the points of a cable, leaving the plug the way it points and bending without
  // a corner: a cubic spline, whose slopes (v) follow from each other.
  const slopes = (q, first) => {
    const n = q.length - 1, c = [0], v = [first];
    for (let i = 1; i <= n; i++) {
      const m = (i < n ? 4 : 2) - c[i - 1];
      c[i] = 1 / m;
      v[i] = (3 * ((q[i + 1] ?? q[i]) - q[i - 1]) - v[i - 1]) / m;
    }
    for (let i = n - 1; i > 0; i--) v[i] -= c[i] * v[i + 1];
    return v;
  };
  const thread = ([h, ...p]) => {
    const [t, s] = p, l = Math.hypot(s.x - t.x, s.y - t.y) / (Math.hypot(t.x - h.x, t.y - h.y) || 1);
    const vx = slopes(p.map((q) => q.x), (t.x - h.x) * l), vy = slopes(p.map((q) => q.y), (t.y - h.y) * l);
    let d = `M${f1(h.x + (t.x - h.x) * 0.7)} ${f1(h.y + (t.y - h.y) * 0.7)}L${f1(t.x)} ${f1(t.y)}`;
    for (let i = 1; i < p.length; i++) {
      const a = p[i - 1], b = p[i];
      d += `C${f1(a.x + vx[i - 1] / 3)} ${f1(a.y + vy[i - 1] / 3)} ${f1(b.x - vx[i] / 3)} ${f1(b.y - vy[i] / 3)} ${f1(b.x)} ${f1(b.y)}`;
    }
    return d;
  };

  class Cable {
    constructor(scene, k, ropes, { low = () => 0, under = () => 0, power }) {
      Object.assign(this, { scene, k, low, under, power, in: true, awake: true, quiet: 0, hand: null, pull: { x: 0, y: 0 }, peek: spring(0, 300, 22) });
      this.plug = $(`.plug.${k}`, scene.el);
      this.plug.innerHTML = '<svg aria-hidden="true" viewBox="-28 -12 56 60"><use class="pins" href="#pins"/><use href="#plug"/></svg>';
      this.pins = $('.pins', this.plug);
      this.path = svg('path', {}, ropes);
      this.p = Array.from({ length: N }, () => ({ x: 0, y: 0, vx: 0, vy: 0 }));
    }

    get size() { return this.scene.plug || 1; }
    home() { const p = this.scene.pane[this.k]; return { x: p.x + p.w / 2, y: p.y + p.h + this.low() }; }
    root() {
      const l = this.scene.pill, h = this.home();
      if (h.x < l.x) return { x: l.x + 12, y: l.y + l.h / 2, side: -1 };
      if (h.x > l.x + l.w) return { x: l.x + l.w - 12, y: l.y + l.h / 2, side: 1 };
      return { x: h.x, y: l.y + 6, side: 0 };
    }

    // The points of the resting curve, worked out again only when its server has moved.
    drawn() {
      const h = this.home(), r = this.root(), under = this.under(), id = `${f1(h.x)},${f1(h.y)},${r.x},${r.y},${this.size},${f1(under)}`;
      if (id === this.id) return this.curve;
      this.id = id;
      const [points, l] = even(lie(h, r, this.size, this.k === 'b' ? -1 : 1, under), N - 1);
      this.length = Math.max(l * 1.12, 130 * this.size);
      this.curve = [h, ...points];
      return this.curve;
    }
    place() { this.drawn().forEach((q, i) => Object.assign(this.p[i], { x: q.x, y: q.y, vx: 0, vy: 0 })); }
    floor(x) {
      const l = this.scene.pill, rise = this.scene.el.classList.contains('won') ? this.scene.rise : 0;
      return x > l.x + 8 && x < l.x + l.w - 8 ? l.y - rise : this.scene.H - 6;
    }

    step(dt) {
      const { p } = this;
      if (this.in) {
        const rest = this.drawn(), px = this.pull.x, py = this.pull.y + this.peek.v;
        p[HEAD].x = rest[0].x + px;
        p[HEAD].y = rest[0].y + py;
        p[TAIL].x = rest[1].x + px * 1.6;
        p[TAIL].y = rest[1].y + py;
        let speed = 0;
        for (let i = 2; i < N; i++) {
          const q = p[i], a = p[i - 1], b = p[i + 1] ?? q, ra = rest[i - 1], rb = rest[i + 1] ?? rest[i];
          const ox = q.x - rest[i].x, oy = q.y - rest[i].y;
          const lx = a.x - ra.x + b.x - rb.x - 2 * ox, ly = a.y - ra.y + b.y - rb.y - 2 * oy;
          q.vx = (q.vx + (lx * 900 - ox * 70) * dt) * (1 - 3.4 * dt);
          q.vy = (q.vy + (ly * 900 - oy * 70) * dt) * (1 - 3.4 * dt);
        }
        for (let i = 2; i < N - 1; i++) {
          const q = p[i];
          q.x += q.vx * dt;
          q.y += q.vy * dt;
          speed = Math.max(speed, Math.abs(q.vx), Math.abs(q.vy), Math.abs(q.x - rest[i].x) * 4, Math.abs(q.y - rest[i].y) * 4);
        }
        Object.assign(p[N - 1], { x: rest[N - 1].x, y: rest[N - 1].y });
        this.quiet = speed < 1.4 ? this.quiet + 1 : 0;
        return;
      }
      const seg = this.length / (N - 1 - TAIL), tail = PLUG * this.size, root = this.root();
      for (const q of p) {
        q.ox = q.x;
        q.oy = q.y;
        q.vy += 2300 * dt;
        q.x += q.vx * dt * (1 - 0.9 * dt);
        q.y += q.vy * dt * (1 - 0.9 * dt);
      }
      const hold = (a, b, want, only) => {
        const dx = b.x - a.x, dy = b.y - a.y, d = Math.hypot(dx, dy) || 1e-6;
        if (only && d >= want) return;
        const m = ((d - want) / d) * 0.5;
        a.x += dx * m; a.y += dy * m;
        b.x -= dx * m; b.y -= dy * m;
      };
      for (let n = 0; n < 14; n++) {
        hold(p[HEAD], p[TAIL], tail);
        for (let i = TAIL; i < N - 1; i++) hold(p[i], p[i + 1], seg);
        for (let i = 0; i < N - 2; i++) hold(p[i], p[i + 2], i ? seg * 1.86 : tail + seg * 0.94, true);
        if (this.hand) { p[HEAD].x = this.hand.x; p[HEAD].y = this.hand.y; }
        p[N - 1].x = root.x;
        p[N - 1].y = root.y;
        // The floor, and walls: a loose plug stays where a hand can take it.
        for (let i = this.hand ? 1 : 0; i < N - 1; i++) {
          const q = p[i], r = i < 2 ? 14 * this.size : 4, f = this.floor(q.x) - r;
          q.x = Math.max(2 * r, Math.min(this.scene.W - 2 * r, q.x));
          if (q.y > f) { q.y = f; q.x += (q.ox - q.x) * 0.2; }
        }
      }
      let speed = 0;
      for (const q of p) {
        q.vx = Math.max(-2600, Math.min(2600, (q.x - q.ox) / dt));
        q.vy = Math.max(-2600, Math.min(2600, (q.y - q.oy) / dt));
        speed = Math.max(speed, Math.abs(q.vx), Math.abs(q.vy));
      }
      this.quiet = speed < 9 && !this.hand ? this.quiet + 1 : 0;
    }

    draw() {
      const { p } = this, u = this.scene.u, still = this.in && this.quiet > 20, q = still && !this.pull.y && !this.peek.v ? this.drawn() : p;
      this.path.setAttribute('d', thread(q));
      const turn = Math.atan2(q[TAIL].y - q[HEAD].y, q[TAIL].x - q[HEAD].x) - Math.PI / 2;
      this.plug.style.transform = `translate(${f1(q[HEAD].x * u)}px,${f1(q[HEAD].y * u)}px) rotate(${turn.toFixed(4)}rad) scale(${this.size})`;
      this.pins.style.transform = `scaleY(${this.in ? Math.min(1, Math.max(0, (this.pull.y + this.peek.v) / 13)).toFixed(2) : 1})`;
      if (still || (!this.in && this.quiet > 40)) this.awake = false;
    }

    stir() { this.awake = true; this.quiet = 0; wake(); }
    // A small tug, as from below.
    tug(n = 200) {
      if (calm.matches || !this.in) return;
      for (let i = 3; i < 9; i++) { this.p[i].vx += (i % 2 ? n : -n) * 0.2 + n * 0.5; this.p[i].vy += n * 0.6; }
      this.stir();
    }
    out(vx = 0, vy = 320) {
      if (!this.in) return;
      this.drawn();
      this.in = false;
      this.pull = { x: 0, y: 0 };
      this.peek.set(0);
      this.p.slice(0, 2).forEach((q) => { q.vx = vx; q.vy = vy; });
      this.stir();
      this.settle();
      this.power(this.k, false);
    }
    // The pill grows, and what lies on it rises with it.
    lift() { this.stir(); this.settle(); }
    settle() { if (calm.matches) for (let i = 0; i < 700; i++) this.step(1 / 180); }
    // Back into its server: below it first, then up. A play that does it (who) goes on by itself;
    // after a hand, or a play that has ended meanwhile, Servera answers.
    async back(who) {
      this.who = who;
      if (this.in || this.going) return;
      this.going = true;
      if (!calm.matches) {
        const from = { ...this.p[HEAD] };
        await glide(300, (q) => { const h = this.home(), e = 1 - (1 - q) ** 3; this.hand = { x: from.x + (h.x - from.x) * e, y: from.y + (h.y + 34 - from.y) * e }; this.stir(); });
        await glide(110, (q) => { const h = this.home(); this.hand = { x: h.x, y: h.y + 34 * (1 - q * q) }; this.stir(); });
      }
      this.going = false;
      this.hand = null;
      this.in = true;
      if (calm.matches) this.place();
      for (const q of this.p) { q.vx *= 0.2; q.vy *= 0.2; }
      this.stir();
      this.power(this.k, true, this.who);
    }
  }

  const ropes = svg('svg', { class: 'cables' }, stage);
  const cable = Object.fromEntries(KEYS.map((k) => [k, new Cable(G, k, ropes, {
    low: () => pane[k].dy.v + pane[k].grow.v * (G.card + G.gap),
    // Upright, frankfurt's cable goes down between the two servers below it first.
    under: () => (k === 's' && G.pane.p.y > G.pane.s.y + G.pane.s.h ? G.pane.p.y + G.pane.p.h + pane.p.dy.v : 0),
    power: (...a) => power(...a),
  })]));
  const mine = new Cable(Y, 's', svg('svg', { class: 'cables' }, yard), { power: (...a) => begin(...a) });
  const cables = [...KEYS.map((k) => cable[k]), mine];

  // --- the one loop: runs while something moves -------------------------------------------------

  const STEP = 1 / 180;
  const glides = new Set();
  const glide = (ms, fn) => new Promise((done) => { glides.add({ t: 0, ms, fn, done }); wake(); });
  let running = false, last = 0, debt = 0;
  function wake() {
    if (running) return;
    running = true;
    last = 0;
    requestAnimationFrame(frame);
  }
  function frame(now) {
    const dt = last ? Math.min(0.05, (now - last) / 1000) : 1 / 60;
    last = now;
    for (const g of [...glides]) {
      g.t += dt * 1000;
      const q = Math.min(1, g.t / g.ms);
      g.fn(q);
      if (q === 1) { glides.delete(g); g.done(); }
    }
    debt = Math.min(debt + dt, 0.05);
    const falls = things.filter((t) => t.fall);
    for (const c of cables) {
      const was = c.id;
      if (c.in) c.drawn();
      if (c.id === was && c.peek.v === c.peek.to && !c.peek.s) continue;
      if (calm.matches) c.place();
      c.awake = true;
      c.quiet = 0;
    }
    while (debt >= STEP) {
      debt -= STEP;
      for (const s of springs) {
        if (s.v === s.to && !s.s) continue;
        s.s += ((s.to - s.v) * s.k - s.s * s.c) * STEP;
        s.v += s.s * STEP;
        if (Math.abs(s.to - s.v) < 0.002 && Math.abs(s.s) < 0.02) { s.v = s.to; s.s = 0; }
      }
      for (const t of falls) {
        t.fall.vy += 2600 * STEP;
        t.x.v = t.x.to += t.fall.vx * STEP;
        t.y.v = t.y.to += t.fall.vy * STEP;
        t.r.v = t.r.to += t.fall.vr * STEP;
      }
      for (const c of cables) if (c.awake) c.step(STEP);
    }
    for (const t of falls) if (rect(t).y > G.H + 260) { t.fall = null; t.o.v = t.o.to = 0; }
    draw();
    if (glides.size || falls.length || cables.some((c) => c.awake) || springs.some((s) => s.v !== s.to || s.s)) requestAnimationFrame(frame);
    else running = false;
  }
  function draw() {
    const u = G.u, px = (v) => `${(v * u).toFixed(2)}px`;
    for (const k of KEYS) {
      const s = pane[k];
      s.el.style.transform = s.dy.v ? `translateY(${px(s.dy.v)})` : '';
      s.more.style.transform = s.grow.v ? `translateY(${px(s.grow.v * (G.card + G.gap))})` : '';
      s.more.style.setProperty('--grow', s.grow.v.toFixed(4));
      if (s.place) s.place.style.transform = s.el.style.transform;
    }
    for (const t of things) {
      const y = t.y.v + pane[t.pane].dy.v;
      t.el.style.transform = t.x.v || y || t.r.v || t.z.v !== 1 ? `translate(${px(t.x.v)},${px(y)}) rotate(${t.r.v.toFixed(4)}rad) scale(${t.z.v.toFixed(4)})` : '';
      t.el.style.opacity = t.o.v.toFixed(3);
      t.el.style.visibility = t.o.v < 0.01 ? 'hidden' : 'visible';
    }
    agent.el.style.transform = `translate(${px(agent.x.v)},${px(agent.y.v)})`;
    agent.el.style.opacity = agent.o.v.toFixed(3);
    const [d, head] = route(rect({ ...shop, r: 0, x: { v: 0 }, y: { v: 0 } }), target());
    uses.setAttribute('d', d);
    tip.setAttribute('d', head);
    const a = G.pane.p, b = G.pane.b, y = a.y + G.top + G.card + G.drop / 2 + pane.p.dy.v;
    pair.setAttribute('d', `M${a.x + a.w + 5} ${y}H${b.x - 5}`);
    for (const c of cables) if (c.awake) c.draw();
    slide();
  }

  // --- what is true now ------------------------------------------------------------------------

  const on = { p: true, s: true, b: true };
  const now = { db: 'p', copy: 'b', copying: null, old: null, synced: true, deleted: false, answers: true, auto: true, shop: true, waits: false, held: 0, orders: 48231 };
  const databaseUp = () => !now.deleted && now.answers && on[now.db];
  const shopUp = () => now.shop && on[shop.pane];

  const num = (n) => `${n}`.replace(/\B(?=(\d{3})+$)/g, tr('48,231')[2]);
  const count = () => {
    for (const k of ['p', 'b']) if (k === now.db || (k === now.copy && now.synced)) $('.disk span', unit[k].el).textContent = num(now.orders);
  };
  const rename = (k, standby) => { $('b', unit[k].el).innerHTML = standby ? '<span>postgres-</span>standby' : 'postgres'; };
  const line = (t, text = '', bad = false) => {
    const em = $('em', t.card) ?? $('p', t.card).appendChild(document.createElement('em'));
    em.textContent = text;
    em.className = bad ? 'bad' : t.card.matches('.busy,.waits') ? 'busy' : '';
  };
  // The shop's address, where there is room for it: not in one of the two narrow panes of a phone.
  const address = () => (G.W < 600 && shop.pane !== 's' ? '' : 'shop.example.com');
  // The ring: amber runs while it works, green closes when it is live, red stands when it failed.
  const ring = (t, how) => {
    t.card.classList.remove('busy', 'live', 'bad', 'waits');
    if (!how) return;
    void t.card.offsetWidth;
    t.card.classList.add(how);
  };
  const show = (t, from = 26) => { t.fall = null; t.x.set(0); t.r.set(0); t.y.set(calm.matches ? 0 : from); t.y.go(0); t.z.set(1); t.o.go(1); };
  const hide = (t) => { t.o.go(0); };
  const drop = (t, side = 1) => {
    if (calm.matches) return hide(t);
    t.fall = { vx: side * (30 + Math.random() * 50), vy: -330, vr: side * (0.5 + Math.random() * 0.5) };
    wake();
  };
  const place = (k, text, button, act) => {
    const el = pane[k].place, b = $('button', el);
    if (!button && el.contains(document.activeElement)) (pressed ?? Object.values(ways)[0]).focus({ preventScroll: true });
    el.classList.toggle('on', !!button);
    if (!button) return;
    $('span', el).textContent = text;
    b.textContent = button;
    b.className = text ? '' : 'quiet';
    b.onclick = act;
  };
  // A card that runs and cannot do its work says what it waits for.
  const waiting = (t, for_, else_) => {
    if (t.card.classList.contains('busy')) return;
    t.card.classList.toggle('waits', !!for_);
    line(t, for_ || else_);
  };
  // The rest of the map follows from what is true: the lines, what the cards say, and the room for a
  // standby where there is none. A standby is a service of its own: it goes with its database, and a
  // person adds it again.
  const tell = () => {
    const alone = KEYS.filter((k) => on[k]).length === 1, free = now.db === 'p' ? 'b' : 'p';
    const small = (t) => G.W < 600 && t.pane !== 's';
    front.classList.toggle('off', now.deleted || !on[now.db] || !on[shop.pane]);
    back.classList.toggle('off', now.deleted || !now.copy || !now.synced || !on[now.db] || !on[now.copy]);
    if (now.shop) waiting(shop, on[shop.pane] && (now.waits || !databaseUp()) ? (small(shop) ? tr('Waiting') : tr('Waiting for postgres')) : '', address());
    for (const k of now.deleted ? [] : [now.db, now.copy]) if (k) waiting(unit[k], on[k] && alone && now.auto ? (small(unit[k]) ? tr('Waiting') : tr('Needs one more server')) : '', '');
    if (now.deleted) return;
    place(now.db);
    if (!now.copy && !now.copying && databaseUp() && on[free] && on[HOST]) place(free, '', tr('Add Standby'), () => run((t) => addStandby(t, free)));
    else place(free);
  };

  // --- the voice: the headline and the sentence under it ----------------------------------------

  const head = document.getElementById('say'), why = document.getElementById('why'), told = document.getElementById('told');
  let pressed = null; // the way pressed last: where the keyboard goes back to
  let word = 0, placed = 0, figure = null, touched = false, stands = why.innerHTML;
  const first = stands, opening = [...head.children].map((half) => half.textContent).join('|');
  // Words in [way: ] lead to the guide that proves that way, if home.html has one for it.
  const rich = (text) => text.replace(/\[(\w+):(.*?)\]/g, (_, way, words) => {
    const guide = ways[way]?.dataset.guide;
    return way === 'again' ? `<button type="button">${words}</button>` : guide ? `<a href="${guide}">${words}</a>` : words;
  });
  const plain = (text) => text.replace(/\[\w+:(.*?)\]|<.*?>/g, '$1');
  // A headline comes in two halves, which stand on two lines in an upright window. Only what is new
  // moves: a sentence that stays under the next headline stands still.
  const say = (title, text, aloud = `${title} ${text}`) => {
    const [a, b] = title.split('|'), id = ++word, parts = [head.textContent !== a + BETWEEN + b && head, stands !== text && why].filter(Boolean);
    const put = () => {
      if (parts.includes(head)) head.innerHTML = `<span${/^\d+$/.test(a) ? ' class="n"' : ''}>${figure ?? a}</span>${BETWEEN}<span>${b}</span>`;
      if (parts.includes(why)) why.innerHTML = rich(text);
      stands = text;
      placed = id;
    };
    figure = null;
    if (touched) told.textContent = plain(aloud.replace('|', BETWEEN));
    for (const el of [head, why]) el.getAnimations().forEach((x) => x.cancel());
    if (calm.matches || !parts.length) return put();
    const gone = parts.map((el) => el.animate([{ opacity: 1, transform: 'none' }, { opacity: 0, transform: 'translateY(-.1em)' }], { duration: 110, easing: 'ease-in', fill: 'forwards' }));
    gone[0].onfinish = () => {
      if (id !== word) return;
      put();
      gone.forEach((x) => x.cancel());
      parts.forEach((el) => el.animate([{ opacity: 0, transform: 'translateY(.16em)' }, { opacity: 1, transform: 'none' }], { duration: 420, delay: el === why ? 60 : 0, easing: OUT, fill: 'backwards' }));
    };
  };
  // Counts the seconds in the headline.
  const tick = async (t, to, ms, mid, then) => {
    await t(calm.matches ? 500 : 130);
    for (let i = calm.matches ? to : 0; i <= to; i++) {
      figure = `${i}`;
      if (placed === word) head.firstChild.textContent = figure;
      if (mid === i) then();
      if (!calm.matches) await t(ms);
    }
  };

  // --- visitors ---------------------------------------------------------------------------------

  const folk = $('.folk'), pool = [];
  const send = (points, ms, kind = '') => new Promise((done) => {
    const el = pool.pop() ?? folk.appendChild(document.createElement('i'));
    el.className = kind;
    el.animate(points.map(([x, y, o = 1]) => ({ transform: `translate(${f1(x * G.u)}px,${f1(y * G.u)}px)`, opacity: o })), { duration: ms }).onfinish = () => { pool.push(el); done(); };
  });
  const ease = (q) => (q < 0.5 ? 2 * q * q : 1 - (2 - 2 * q) ** 2 / 2);
  const curve = (a, b, c, d, n = 14) => Array.from({ length: n + 1 }, (_, i) => {
    const t = i / n, m = 1 - t, at = (k) => m * m * m * a[k] + 3 * m * m * t * b[k] + 3 * m * t * t * c[k] + t * t * t * d[k];
    return [at(0), at(1), Math.min(1, t * 5)];
  });
  const along = (path, n = 14) => {
    const l = path.getTotalLength();
    return Array.from({ length: n + 1 }, (_, i) => { const q = path.getPointAtLength(l * ease(i / n)); return [q.x, q.y]; });
  };
  const bounce = ([x, y]) => {
    const s = (Math.random() < 0.5 ? -1 : 1) * (18 + Math.random() * 46), h = 16 + Math.random() * 18;
    return send(Array.from({ length: 11 }, (_, i) => { const t = i / 10; return [x + s * t, y - h * 4 * t * (1 - t * 0.55) + 90 * t * t * t, 1 - Math.max(0, t - 0.6) * 2.5]; }), 620, 'bad');
  };
  // An order is written to the database, then to its standby; only then it counts.
  const order = async () => {
    // Not while the line swings over to the other database.
    while (Math.abs(aim.to - aim.v) > 0.01) await new Promise((ok) => setTimeout(ok, 120));
    await send(along(uses), 760);
    if (!databaseUp()) return;
    if (now.copy && now.synced && on[now.copy] && getComputedStyle(back).display !== 'none') {
      const line = along(pair, 10);
      await send(now.db === 'p' ? line : line.reverse(), 820);
    }
    if (!databaseUp()) return;
    now.orders++;
    count();
  };
  // Visitors come from above, one after the other on one way in.
  const visitor = async () => {
    const r = rect(shop), x = r.x + r.w / 2, end = [x, r.y + 5], top = G.pane[shop.pane].y - G.sky;
    await send(Array.from({ length: 9 }, (_, i) => [x, top + (end[1] - top) * ease(i / 8), Math.min(1, i / 2)]), 760);
    if (!shopUp() || !(databaseUp() || now.waits)) return bounce(end);
    if (now.waits) return void now.held++;
    return order();
  };
  let seen = true;
  const flow = () => {
    setTimeout(flow, 620 + Math.random() * 620);
    if (seen && !document.hidden && !calm.matches && KEYS.some((k) => on[k])) visitor();
  };

  // --- plays: one at a time, a new one ends the one before ---------------------------------------

  const STOP = Symbol('stop');
  let play = 0;
  const run = (fn) => {
    const id = ++play;
    if (stage.classList.contains('won')) {
      stage.classList.remove('won');
      for (const b of Object.values(ways)) b.classList.remove('done');
    }
    clear();
    const t = (ms) => new Promise((ok, no) => { setTimeout(() => (id === play ? ok() : no(STOP)), ms); });
    fn(t).catch((e) => { if (e !== STOP) throw e; });
  };
  const clear = () => {
    close();
    agent.o.go(0);
    us.getAnimations().forEach((a) => a.cancel());
    if (next.o.to && !next.fall) hide(next);
    if (!shop.o.to) show(shop, 0);
    for (const k of KEYS) pane[k].grow.go(k !== 's' && k === shop.pane ? 1 : 0);
    for (const k of ['p', 'b']) {
      pane[k].dy.go(0);
      // A standby that was still being copied is none yet.
      if (k !== now.db && !now.copy && !unit[k].fall) hide(unit[k]);
    }
    for (const t of [unit.p, unit.b, shop]) {
      if (t.card.classList.contains('busy')) { ring(t); line(t, t === shop ? address() : ''); }
      lean(t);
    }
    Object.assign(now, { waits: false, held: 0, copying: null });
    tell();
  };
  const lean = (t, r = 0, y = 0) => { if (!t.fall && t.o.to) { t.r.go(r); t.y.go(y); } };

  const ways = Object.fromEntries([...stage.querySelectorAll('[data-way]')].map((b) => [b.dataset.way, b]));
  const done = (way) => ways[way]?.classList.add('done');
  // The keyboard goes to the question, and back to where it came from.
  let keys = false;
  addEventListener('keydown', () => { keys = true; }, true);
  addEventListener('pointerdown', () => { keys = false; }, true);
  const offer = (b) => { if (keys) b.focus({ preventScroll: true }); };

  // Everything well again, before the next way is tried. The plug that is pulled is always paris:
  // for that the database moves back there.
  const heal = async (t, there) => {
    const broken = KEYS.some((k) => !on[k]) || now.deleted || !now.copy || !now.synced || shop.pane !== 's' || !now.answers;
    for (const k of KEYS) if (!on[k]) cable[k].back(play);
    if (broken) await t(calm.matches ? 0 : 480);
    if (there && now.db !== 'p') {
      for (const k of ['p', 'b']) hide(unit[k]);
      await t(180);
      Object.assign(now, { db: 'p', copy: null });
      rename('p', false);
      aim.go(0);
    }
    const other = now.db === 'p' ? 'b' : 'p';
    if (now.deleted || !unit[now.db].o.to) show(unit[now.db]);
    if (!now.copy) { rename(other, true); show(unit[other]); }
    if (shop.pane !== 's') { hide(shop); for (const k of ['p', 'b']) pane[k].grow.go(0); await t(180); stand(shop, 's', 0); line(shop, address()); show(shop, 0); }
    Object.assign(now, { copy: other, old: null, synced: true, deleted: false, answers: true, auto: true, shop: true });
    for (const k of ['p', 'b']) { place(k); ring(unit[k]); line(unit[k]); }
    tell();
    count();
    if (broken) await t(calm.matches ? 0 : 260);
  };

  // --- ship a broken version -------------------------------------------------------------------

  const us = $('.us');
  const ship = async (t) => {
    await heal(t);
    say(tr('Not so|fast.'), tr('Servera is the [ship:first visitor]: it opens your pages on the new version before anyone else.'));
    pane.s.grow.go(1);
    for (const k of ['p', 'b']) pane[k].dy.go(G.push);
    ring(next, 'busy');
    line(next, `${tr('Building')} · 0:01`);
    show(next, -30);
    for (let s = 3; s <= 41; s += 2) { await t(58); line(next, `${tr('Building')} · 0:${String(s).padStart(2, '0')}`); }
    const r = rect(next), top = rect(shop).y, wait = [Math.min(r.x + r.w + 12, G.W - 11), r.y + r.h / 2], inside = [r.x + r.w - 60, r.y + r.h / 2];
    const at = ([x, y], o = 1) => ({ transform: `translate(${x * G.u}px,${y * G.u}px)`, opacity: o });
    const move = (frames, ms, easing = OUT) => { us.getAnimations().forEach((a) => a.cancel()); return us.animate(frames, { duration: calm.matches ? 1 : ms, easing, fill: 'forwards' }); };
    line(next, tr('Its first visitor is Servera'));
    const x = r.x + r.w * 0.74;
    move(curve([x, top - G.top - G.sky], [x, top - G.top], [wait[0] + Math.min(26, G.W - wait[0] - 11), r.y - 60], wait).map(([a, b, o]) => at([a, b], o)), 900, 'cubic-bezier(.4,0,.3,1)');
    await t(980);
    for (const page of ['/', '/cart', '/checkout']) {
      move([at(wait), at(inside)], 220, 'ease-in');
      await t(230);
      line(next, tr('Opening {page}', { page }));
      await t(page === '/checkout' ? 620 : 430);
      if (page === '/checkout') break;
      move([at(inside), at(wait)], 260);
      await t(300);
    }
    ring(next, 'bad');
    line(next, tr('/checkout answers 500'), true);
    move([at(inside), at([Math.min(wait[0] + 26, G.W - 11), wait[1] - 10]), at(wait)], 420);
    say(tr('Nobody|saw it.'), tr('Not switched: /checkout answers 500 on the new version. Visitors still have the version before.'));
    await t(2600);
    move([at(wait), at([wait[0] + 40, wait[1] - 120], 0)], 500, 'ease-in');
    drop(next);
    await t(420);
    pane.s.grow.go(0);
    for (const k of ['p', 'b']) pane[k].dy.go(0);
    done('ship');
    await finale(t);
  };

  // --- delete the database ---------------------------------------------------------------------

  const remove = async (t, title, text, way) => {
    const { db, copy } = now;
    // The standby goes with its database, and so does the automatic takeover.
    Object.assign(now, { deleted: true, copy: null, auto: false });
    tell();
    drop(unit[db], db === 'p' ? -1 : 1);
    place(db, tr('postgres deleted'), tr('Put Back'), () => run((t2) => putBack(t2, way, copy)));
    offer($('button', pane[db].place));
    say(title, text);
    await t(130);
    if (copy) drop(unit[copy], copy === 'p' ? -1 : 1);
  };
  const putBack = async (t, way, copy) => {
    const { db } = now;
    for (const k of new Set([HOST, db])) if (!on[k]) await cable[k].back(play);
    place(db);
    show(unit[db], 40);
    ring(unit[db], 'live');
    now.deleted = false;
    now.answers = true;
    tell();
    say(tr('Every row|is back.'), tr(copy ? 'All {n} orders are where they were. The standby was only a copy: add it again.' : 'All {n} orders are where they were.', { n: num(now.orders) }));
    done(way);
    await t(2600);
    if (!on[shop.pane]) return again(t);
    await finale(t);
  };
  const addStandby = async (t, k) => {
    now.copying = k;
    tell();
    rename(k, true);
    ring(unit[k], 'busy');
    line(unit[k], tr('Copying'));
    show(unit[k], 0);
    const disk = $('.disk span', unit[k].el);
    glide(calm.matches ? 0 : 1600, (q) => { if (now.copying === k) disk.textContent = num(Math.round(now.orders * q)); });
    await t(1700);
    line(unit[k]);
    ring(unit[k], 'live');
    Object.assign(now, { copy: k, copying: null, old: null, synced: true, auto: true });
    tell();
    count();
    await finale(t);
  };

  // --- let an agent loose -----------------------------------------------------------------------

  const ask = $('.ask');
  const open = (is) => { ask.classList.toggle('open', is); stage.classList.toggle('asks', is); };
  const close = () => {
    if (!ask) return;
    const held = ask.contains(document.activeElement);
    open(false);
    if (held) ways.agent.focus({ preventScroll: true });
  };
  addEventListener('keydown', (e) => { if (e.key === 'Escape' && ask?.classList.contains('open')) $('.no', ask).click(); });
  // What it says stays on the map, also near its right edge.
  const speak = (text) => {
    agent.tag.textContent = text;
    agent.tag.style.transform = `translateX(${Math.min(0, G.W - 8 - agent.x.to - 17 - agent.tag.offsetWidth / G.u) * G.u}px)`;
  };
  const gate = () => { const b = ways.agent.getBoundingClientRect(), s = stage.getBoundingClientRect(); return [(b.left + b.width / 2 - s.left) / G.u - 8, G.pill.y]; };
  const loose = async (t) => {
    await heal(t);
    const r = rect(unit[now.db]), p = G.pane[now.db], [x, y] = gate(), inner = now.db === 'p' ? 1 : -1;
    if (agent.o.v < 0.5) { agent.x.set(x); agent.y.set(y); }
    say(tr('Here|it comes.'), tr('An agent has your project, and a migration that failed.'));
    agent.o.go(1);
    agent.x.go(p.x + p.w / 2 + inner * p.w * 0.3);
    agent.y.go(p.y + p.h + 44);
    speak(tr('Agent'));
    await t(1400);
    agent.x.go(r.x + r.w * 0.68);
    agent.y.go(r.y + r.h * 0.66);
    speak(tr('I’ll delete postgres and start over.'));
    await t(1500);
    unit[now.db].z.go(0.975);
    await t(160);
    unit[now.db].z.go(1);
    ring(unit[now.db], 'busy');
    line(unit[now.db], G.W < 600 ? tr('Waiting') : tr('Waiting for your yes'));
    speak(tr('Agent'));
    open(true);
    offer($('.no', ask));
    say(tr('It has to|ask you.'), tr('Deleting a database [agent:waits for a person’s yes].'));
    const answer = await Promise.race([
      new Promise((ok) => { for (const way of ['no', 'yes']) $(`.${way}`, ask).onclick = () => ok(way); }),
      t(600000).then(() => 'none'),
    ]);
    close();
    ring(unit[now.db]);
    line(unit[now.db]);
    if (answer === 'yes') {
      agent.o.go(0);
      return remove(t, tr('You said|yes.'), tr('Even so, postgres is [delete:kept for seven days], with its data.'), 'agent');
    }
    if (answer === 'no') say(tr('You said|no.'), tr('postgres stays. The agent is told not to try another way.'));
    else say(tr('Nobody|answered.'), tr('So it was refused, and nothing was changed.'));
    agent.x.go(p.x + p.w / 2 + inner * p.w * 0.3);
    agent.y.go(p.y + p.h + 44);
    speak(tr('OK. I’ll fix the migration.'));
    done('agent');
    await t(2600);
    agent.x.go(x);
    agent.y.go(y + 30);
    agent.o.go(0);
    await finale(t);
  };

  // --- pull the plug: what Servera does about a server that is gone, or back ---------------------

  const power = (k, is, who) => {
    on[k] = is;
    pane[k].el.classList.toggle('off', !is);
    for (const t of [unit.p, unit.b, shop]) if (t.pane === k) t.el.classList.toggle('off', !is);
    cable[k].plug.setAttribute('aria-label', tr(is ? 'Pull the plug of {server}' : 'Plug in {server}', { server: NAME[k] }));
    document.documentElement.classList.toggle('out', KEYS.every((x) => !on[x]));
    tell();
    if (who !== play) run((t) => settle(t, k, is));
  };
  const settle = async (t, k, is) => {
    const left = KEYS.filter((x) => on[x]);
    if (now.copy && !on[now.copy]) now.synced = false;
    await t(calm.matches ? 0 : 160);
    now.answers = left.length > 1 || !now.auto;
    tell();
    if (!left.length) return say(tr('That one|is on you.'), tr('Plug one back in.'));
    if (left.length === 1 && now.auto) return say(tr('It takes|two.'), tr('One server alone never decides that the others are gone. Plug one back in.'));
    if (!on[HOST]) {
      if ((!now.deleted && !on[now.db]) || !on[shop.pane]) return say(tr('It waits|for you.'), tr('Servera itself runs on {server}, and moves nothing until that one is back.', { server: NAME[HOST] }));
      if (!is && k === HOST && !now.copy) return say(tr('Nobody|noticed.'), tr('Only Servera itself runs on that one. What it has started goes on without it.'));
    }
    if (!now.deleted && !on[now.db]) {
      if (now.copy && on[now.copy] && now.synced) return takeover(t);
      return say(tr('It waits|for you.'), tr('postgres has its newest rows on {server}. Plug that one back in.', { server: NAME[now.db] }));
    }
    if (!on[shop.pane]) return again(t);
    if (now.deleted && is) return say(tr('It is|back.'), k === shop.pane ? tr('shop starts again, too.') : tr('What you delete is kept for seven days, with its data.'));
    if (!is) return now.copy === k ? without(t) : say(tr('Nobody|noticed.'), tr('Nothing ran on that one.'));
    say(tr('It is|back.'),
      k === now.old ? tr('Its old database stays off: two must never take orders at once.')
      : k === now.copy ? tr('Its copy catches up, and every order waits for it again.')
      : k === now.db ? tr('postgres starts again where it stopped.')
      : k === shop.pane ? tr('shop starts again, too.')
      : tr('Nothing moves back by itself.'));
    if (!now.copy || !on[now.copy] || now.synced) return;
    ring(unit[now.copy], 'busy');
    line(unit[now.copy], tr('Catching up'));
    await t(1500);
    line(unit[now.copy]);
    ring(unit[now.copy], 'live');
    now.synced = true;
    tell();
    count();
  };
  const takeover = async (t) => {
    const from = now.db, to = now.copy;
    now.answers = false;
    const text = tr('One server is gone. The other two agree, and the standby takes over.');
    tell();
    say(tr('0|seconds.'), text, text);
    await tick(t, 37, 72, 15, () => { ring(unit[to], 'busy'); line(unit[to], tr('Taking over')); });
    Object.assign(now, { db: to, copy: null, old: from, answers: true });
    hide(unit[from]);
    rename(to, false);
    line(unit[to]);
    ring(unit[to], 'live');
    aim.go(to === 'b' ? 1 : 0);
    tell();
    say(tr('37|seconds.'), tr('The median of 189 takeovers in a [plug:72-hour test]. No confirmed write was lost. Beta: you turn it on.'));
    done('plug');
    if (!on[shop.pane]) { await t(3000); return again(t); }
    await finale(t);
  };
  const without = async (t) => {
    const text = now.copy === HOST ? tr('Only the copy and Servera itself run on that one. postgres goes on without them.') : tr('Only the copy runs on that one. postgres goes on without it.');
    now.waits = true;
    tell();
    say(tr('One|moment.'), text);
    await t(1700);
    now.waits = false;
    tell();
    say(tr('Orders|go on.'), text, tr('Orders|go on.'));
    for (; now.held > 0; now.held--) { order(); await t(70); }
    done('plug');
    await finale(t);
  };
  const again = async (t) => {
    const k = [now.copy, now.db, 'p', 'b'].find((x) => x && on[x]), from = shop.pane;
    const text = tr('shop keeps nothing on its disk, so it starts again on {server}, from a copy of its image.', { server: NAME[k] });
    now.shop = false;
    tell();
    say(tr('A few|minutes.'), text);
    await t(2400);
    hide(shop);
    pane[k].grow.go(1);
    if (from !== 's') pane[from].grow.go(0);
    await t(260);
    shop.el.classList.remove('off');
    stand(shop, k, 1);
    ring(shop, 'busy');
    line(shop, tr('Starting'));
    show(shop, -20);
    await t(900);
    ring(shop, 'live');
    line(shop, address());
    now.shop = true;
    tell();
    say(tr('Open|again.'), text, tr('Open|again.'));
    done('plug');
    await finale(t);
  };

  // --- all four done: the pill opens into the line that installs it ------------------------------

  const finale = async (t) => {
    if (stage.classList.contains('won') || Object.values(ways).some((b) => !b.classList.contains('done'))) return;
    await t(3400);
    const held = $('.ways').contains(document.activeElement);
    say(tr('Still|here.'), tr('Now put your own on it, or [again:break it again].'));
    stage.classList.add('won');
    for (const k of KEYS) if (!cable[k].in) cable[k].lift();
    if (held) $('.line button').focus({ preventScroll: true });
  };

  // --- hands -----------------------------------------------------------------------------------

  let peeps = false;
  const start = {
    ship,
    delete: async (t) => { await heal(t); await remove(t, tr('Gone.|For now.'), tr('What you delete is [delete:kept for seven days], with its data.'), 'delete'); },
    agent: loose,
    plug: async (t) => { await heal(t, true); cable.p.tug(500); await t(calm.matches ? 0 : 120); cable.p.out(-120); },
  };
  why.addEventListener('click', (e) => {
    if (!e.target.closest('button')) return;
    run(async (t) => { await heal(t, true); say(opening, first); });
    pressed = Object.values(ways)[0];
    offer(pressed);
  });
  // Under the pointer, a way touches what it is about to break.
  const nudge = {
    ship: (is) => lean(shop, 0, is ? -7 : 0),
    delete: (is) => { lean(unit[now.db], is ? -0.035 : 0, is ? 4 : 0); if (now.copy) lean(unit[now.copy], is ? 0.035 : 0, is ? 4 : 0); },
    agent: (is) => {
      const [x, y] = gate();
      if (is ? agent.o.v > 0.5 : !peeps) return;
      peeps = is;
      if (is) { agent.x.set(x); agent.y.set(y + 14); speak(''); }
      agent.y.go(is ? y - 34 : y + 14);
      agent.o.go(is ? 1 : 0);
    },
    plug: (is) => cable.p.peek.go(is ? 9 : 0),
  };
  for (const [way, b] of Object.entries(ways)) {
    b.addEventListener('click', () => { touched = true; peeps = false; pressed = b; run(start[way]); });
    for (const is of [true, false]) b.addEventListener(is ? 'pointerenter' : 'pointerleave', (e) => { if (e.pointerType === 'mouse' && !calm.matches) nudge[way](is); });
  }

  // A plug follows the hand: it sticks a little, comes out, and is drawn in again at its socket. Let
  // go near it, after bringing it closer, it finds the rest of the way.
  const grip = (c) => {
    let grab = null, dragged = false;
    c.plug.addEventListener('pointerenter', (e) => { if (e.pointerType === 'mouse' && c.in) c.peek.go(4); });
    c.plug.addEventListener('pointerleave', () => c.peek.go(0));
    c.plug.addEventListener('pointerdown', (e) => {
      if (e.button || c.going) return;
      c.plug.setPointerCapture(e.pointerId);
      const at = c.scene.spot(e);
      dragged = false;
      grab = { at, dx: c.p[HEAD].x - at.x, dy: c.p[HEAD].y - at.y, far: c.in ? 0 : 99 };
    });
    c.plug.addEventListener('pointermove', (e) => {
      if (!grab) return;
      const at = c.scene.spot(e), dx = at.x - grab.at.x, dy = at.y - grab.at.y;
      if (!dragged && Math.hypot(dx, dy) < 4) return;
      dragged = touched = true;
      c.plug.classList.add('held');
      if (c.in) {
        c.peek.go(0);
        c.pull = { x: Math.max(-3, Math.min(3, dx * 0.1)), y: Math.max(0, Math.min(11, dy * 0.36)) };
        c.stir();
        if (dy < 30 && Math.hypot(dx, dy) < 52) return;
        c.out(dx, dy);
        grab.far = 0;
      }
      const h = c.home(), r = c.root(), want = { x: at.x + grab.dx, y: at.y + grab.dy };
      const far = Math.hypot(want.x - r.x, want.y - r.y), reach = c.length + 20;
      if (far > reach) { want.x = r.x + ((want.x - r.x) * reach) / far; want.y = r.y + ((want.y - r.y) * reach) / far; }
      c.hand = want;
      c.stir();
      const near = grab.near = Math.hypot(want.x - h.x, want.y - h.y);
      grab.far = Math.max(grab.far, near);
      if (near < 30 && grab.far > 56) { grab = null; c.plug.classList.remove('held'); c.back(); }
    });
    const release = () => {
      if (!grab) return;
      const meant = !c.in && grab.near < 110 && grab.far > grab.near + 40;
      grab = null;
      c.plug.classList.remove('held');
      c.hand = null;
      c.pull = { x: 0, y: 0 };
      c.stir();
      if (meant) c.back();
    };
    c.plug.addEventListener('pointerup', release);
    c.plug.addEventListener('pointercancel', release);
    c.plug.addEventListener('click', () => {
      if (dragged) { dragged = false; return; }
      touched = true;
      if (c.in) c.out(c.k === 'p' ? -90 : 90);
      else c.back();
    });
  };
  for (const k of KEYS) grip(cable[k]);

  // --- a second to go back to -------------------------------------------------------------------
  // The line of seconds follows the hand and comes to rest on one of them. Second 0 is the mistake:
  // there is nothing after it to go to, and before it every order is there.

  const time = document.getElementById('second'), track = $('.seconds', time), dots = $('div', track), mistake = $('p', track);
  const clock = $('.clock', time), sum = $('.count b', time);
  const at = spring(-2, 210, 27), HOUR = 3600;
  let second = -1, gap = 1, film = true;
  // The shop sells about one a second, not evenly.
  const orders = (n) => {
    let left = n < 0 ? 48231 : 0;
    for (let i = 1; i < -n; i++) left -= [1, 0, 2, 1, 1, 0, 3, 1, 0, 1][i % 10];
    return left;
  };
  const choose = (n) => {
    if (n === second) return;
    const turns = !n !== !second;
    second = n;
    clock.textContent = new Date(Date.UTC(2000, 0, 1, 14, 2, 7 + n)).toISOString().slice(11, 19);
    time.classList.toggle('lost', !n);
    track.setAttribute('aria-valuenow', n);
    track.setAttribute('aria-valuetext', tr(n ? '{time}, {n} orders' : '{time}, no orders', { time: clock.textContent, n: num(orders(n)) }));
    sum.textContent = num(orders(n));
    // All of them are there or none is: the number changes at once, and lands.
    if (turns && !calm.matches) sum.animate([{ opacity: 0, transform: `translateY(${n ? '' : '-'}.22em)` }, { opacity: 1, transform: 'none' }], { duration: 340, easing: OUT });
  };
  const slide = () => {
    const x = -at.v * gap;
    dots.style.transform = `translateX(${(x % gap).toFixed(2)}px)`;
    mistake.style.transform = `translateX(${x.toFixed(2)}px)`;
    choose(Math.max(-HOUR, Math.min(0, Math.round(at.v))) || 0);
  };
  const reach = (n) => { film = false; at.go(Math.max(-HOUR, Math.min(0, Math.round(n)))); };
  const go = $('.go', time), press = document.createElement('button');
  press.type = 'button';
  press.textContent = go.textContent;
  go.replaceChildren(press);
  // Pressed before the mistake was made: the second before it.
  press.addEventListener('click', () => reach(film ? -1 : at.to - 1));
  for (const [name, value] of Object.entries({ role: 'slider', tabindex: 0, 'aria-label': tr('The second to go back to'), 'aria-valuemin': -HOUR, 'aria-valuemax': 0 })) track.setAttribute(name, value);
  track.removeAttribute('aria-hidden');
  track.addEventListener('keydown', (e) => {
    const to = { ArrowLeft: at.to - 1, ArrowDown: at.to - 1, ArrowRight: at.to + 1, ArrowUp: at.to + 1, PageDown: at.to - 10, PageUp: at.to + 10, Home: -HOUR, End: 0 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    reach(to);
  });
  let drag = null;
  track.addEventListener('pointerdown', (e) => {
    if (e.button) return;
    track.setPointerCapture(e.pointerId);
    drag = { x: e.clientX, v: at.v, far: 0, trail: [] };
  });
  track.addEventListener('pointermove', (e) => {
    if (!drag) return;
    const dx = e.clientX - drag.x;
    drag.far = Math.max(drag.far, Math.abs(dx));
    if (drag.far < 4) return;
    film = false;
    track.classList.add('held');
    drag.trail = [...drag.trail.filter((q) => e.timeStamp - q.t < 90), { t: e.timeStamp, x: e.clientX }];
    const to = drag.v - dx / gap;
    at.set(Math.max(-HOUR, to > 0 ? to * 0.18 : to));
  });
  const leave = (e) => {
    if (!drag) return;
    const { far, trail } = drag, a = trail[0], b = trail.at(-1);
    drag = null;
    track.classList.remove('held');
    // A tap goes to the second it touches; a throw goes on a little.
    if (far < 4) { if (e.type === 'pointerup') reach(at.v + Math.round((e.clientX - innerWidth / 2) / gap)); return; }
    reach(at.v - (b.t > a.t ? ((b.x - a.x) / (b.t - a.t)) * 170 / gap : 0));
  };
  track.addEventListener('pointerup', leave);
  track.addEventListener('pointercancel', leave);
  // Two fingers sideways on a trackpad are a hand, too.
  let rests = 0;
  track.addEventListener('wheel', (e) => {
    if (Math.abs(e.deltaX) <= Math.abs(e.deltaY)) return;
    e.preventDefault();
    film = false;
    at.set(Math.max(-HOUR, Math.min(0, at.v + e.deltaX / gap)));
    clearTimeout(rests);
    rests = setTimeout(() => reach(at.v), 120);
  }, { passive: false });
  // When it is first seen, the mistake is made.
  new IntersectionObserver(async ([e], watch) => {
    if (!e.isIntersecting) return;
    watch.disconnect();
    for (const n of calm.matches ? [0] : [-1, 0]) {
      if (!calm.matches) await new Promise((ok) => { setTimeout(ok, 950); });
      if (film) at.go(n);
    }
    film = false;
  }, { threshold: 0.6 }).observe(time);

  // --- the last scene: copying the line plugs the server in; the plug alone copies nothing --------

  const copy = $('.line button', yard), wait = { el: $('.unit', yard), o: null };
  const begin = (k, is) => {
    $('.pane', yard).classList.toggle('off', !is);
    mine.plug.setAttribute('aria-label', tr(is ? 'Unplug your server' : 'Plug in your server'));
    wait.el.animate(is ? [{ opacity: 0, transform: `translateY(${26 * Y.u}px)` }, { opacity: 1, transform: 'none' }] : [{ opacity: 1 }, { opacity: 0 }], { duration: calm.matches ? 0 : is ? 600 : 120, easing: OUT, fill: 'forwards' });
  };
  copy.addEventListener('click', () => mine.back());
  grip(mine);
  // Until it is touched it lies as it is drawn in the page.
  const loosen = () => {
    const root = mine.root(), s = mine.size, p = mine.p;
    mine.drawn();
    mine.in = false;
    yard.dataset.loose.split(' ').forEach((at, i) => { const [x, y] = at.split(',').map(Number); Object.assign(p[i], { x: root.x + x * s, y: root.y + y * s, vx: 0, vy: 0 }); });
    mine.length = p.reduce((l, q, i) => (i > TAIL ? l + Math.hypot(q.x - p[i - 1].x, q.y - p[i - 1].y) : 0), 0);
  };

  // --- begin -----------------------------------------------------------------------------------

  const fit = () => {
    for (const s of [G, Y]) {
      s.measure();
      s.el.querySelectorAll('.lines,.cables').forEach((el) => el.setAttribute('viewBox', `0 0 ${s.W} ${s.H}`));
    }
    gap = parseFloat(getComputedStyle(dots).backgroundSize) || gap;
    for (const c of cables) { if (c.in) c.place(); else if (c === mine) loosen(); c.stir(); }
    draw();
  };
  next.o.set(0);
  mine.in = false;
  fit();
  const sizes = new ResizeObserver(fit);
  for (const s of [stage, yard]) {
    sizes.observe(s);
    new IntersectionObserver(([e]) => { s.classList.toggle('away', !e.isIntersecting); if (s === stage) seen = e.isIntersecting; }).observe(s);
    s.classList.add('live');
  }
  flow();
  // Untouched, the first plug slips a little, twice. Then it falls, as things do. Nobody asked for it,
  // so nothing is said aloud.
  let idle = 0;
  for (const e of ['pointermove', 'pointerdown', 'keydown', 'scroll']) addEventListener(e, () => { idle = 0; }, { passive: true, capture: true });
  const slip = (second) => {
    if (touched || calm.matches) return;
    if (seen && !document.hidden) {
      idle++;
      if (second === 3 || second === 9) {
        cable.p.peek.go(11);
        setTimeout(() => { if (!touched) cable.p.peek.go(0); }, 260);
      }
      if (idle >= 18 && scrollY < 60) return run(start.plug);
    }
    setTimeout(slip, 1000, second + 1);
  };
  setTimeout(slip, 1000, 1);
})();
