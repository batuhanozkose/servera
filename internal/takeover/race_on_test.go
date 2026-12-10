//go:build race

package takeover

// raceOn: the race detector slows the simulation tenfold; under it a few runs check for data races,
// and CI runs the full simulation without it.
const raceOn = true
