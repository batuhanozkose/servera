import type { CSSProperties } from 'react'

// A fixed, hand-spread burst (no randomness in render): angle in degrees, distance in px, shape.
const PIECES: Array<[number, number, 'dot' | 'bar', number]> = [
  [-160, 34, 'bar', 1], [-135, 44, 'dot', 2], [-112, 38, 'bar', 3], [-90, 46, 'dot', 4],
  [-68, 36, 'bar', 5], [-45, 44, 'dot', 6], [-20, 34, 'bar', 7], [10, 40, 'dot', 8],
  [35, 30, 'bar', 1], [150, 30, 'dot', 3], [178, 38, 'bar', 5], [-100, 26, 'dot', 7],
]

/** A short, one-time burst around a success mark. Hidden for reduced motion. */
export function Confetti() {
  return (
    <span aria-hidden className="pointer-events-none absolute inset-0 motion-reduce:hidden">
      {PIECES.map(([deg, dist, shape, slot], i) => {
        const rad = (deg * Math.PI) / 180
        const style = {
          '--dx': `${Math.cos(rad) * dist}px`,
          '--dy': `${Math.sin(rad) * dist}px`,
          '--rot': `${deg * 2}deg`,
          background: `var(--series-${slot})`,
          animationDelay: `${(i % 4) * 25}ms`,
        } as CSSProperties
        return (
          <span
            key={i}
            style={style}
            className={
              'absolute top-1/2 left-1/2 animate-confetti opacity-0 ' +
              (shape === 'dot' ? '-mt-[2.5px] -ml-[2.5px] size-[5px] rounded-full' : '-mt-[1.5px] -ml-[4px] h-[3px] w-[8px] rounded-[1px]')
            }
          />
        )
      })}
    </span>
  )
}
