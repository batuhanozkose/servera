package server

import (
	"cmp"
	"slices"
)

// layoutNode is one card for layeredLayout.
type layoutNode struct {
	ID       string
	Name     string
	Database bool
}

const (
	layoutColumn = 360.0 // card width (292) and the gap between cards
	layoutRow    = 250.0 // card height (about 190) and the gap between rows
	// layoutMaxRow cards fit side by side before a level wraps onto a second line.
	layoutMaxRow = 6
)

// layeredLayout arranges cards so connections read top to bottom, whatever the project: a
// service sits below the services that use it, so the apps people reach come first and the
// databases they share are at the bottom. edges are [user, used] pairs. Returns the top-left
// corner of each card.
//
// It is a small Sugiyama layout:
//  1. Cycles (two services that reference each other) are broken with Eades, Lin and Smyth's
//     greedy order, so no service is pushed down once per cycle it is in.
//  2. Each service gets the level below its lowest user (longest path); every database goes to
//     one bottom level. Apps connected to nothing stand in a column beside the graph.
//  3. Within a level, cards are ordered by the average position of their neighbours, sweeping
//     down and up a few times, which keeps lines short and seldom crossed.
//  4. A level wider than layoutMaxRow wraps onto more lines; every line is centred.
func layeredLayout(nodes []layoutNode, edges [][2]string) map[string][2]float64 {
	known := map[string]layoutNode{}
	for _, n := range nodes {
		known[n.ID] = n
	}
	// The connections, once each, between known cards.
	type edge struct{ from, to string }
	seen := map[edge]bool{}
	var es []edge
	for _, e := range edges {
		k := edge{e[0], e[1]}
		_, okA := known[k.from]
		_, okB := known[k.to]
		if !okA || !okB || k.from == k.to || seen[k] {
			continue
		}
		seen[k] = true
		es = append(es, k)
	}
	byName := func(a, b layoutNode) int {
		if a.Database != b.Database {
			if a.Database {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	}
	sorted := slices.Clone(nodes)
	slices.SortFunc(sorted, byName)

	// 1. A greedy order with few edges pointing back; those are left out of the levels.
	order := greedyOrder(sorted, func(yield func(from, to string)) {
		for _, e := range es {
			yield(e.from, e.to)
		}
	})
	rank := map[string]int{}
	for i, id := range order {
		rank[id] = i
	}
	var forward []edge
	for _, e := range es {
		if rank[e.from] < rank[e.to] {
			forward = append(forward, e)
		}
	}
	linked := map[string]bool{}
	for _, e := range es {
		linked[e.from], linked[e.to] = true, true
	}

	// 2. Levels: longest path from the services nobody uses, in the order's (topological) order.
	level := map[string]int{}
	usersOf := map[string][]string{}
	for _, e := range forward {
		usersOf[e.to] = append(usersOf[e.to], e.from)
	}
	for _, id := range order {
		for _, u := range usersOf[id] {
			level[id] = max(level[id], level[u]+1)
		}
	}
	bottom, apps := 0, false
	for _, n := range nodes {
		if !n.Database {
			apps = true
			if linked[n.ID] {
				bottom = max(bottom, level[n.ID])
			}
		}
	}
	if apps {
		bottom++ // the databases' own level, below every app
	}
	// Apps connected to nothing stand in a column of their own beside the graph (below), so the
	// rows show only how requests flow. With no connections at all, everything is that "column".
	var aside []string
	for _, n := range sorted {
		if !n.Database && !linked[n.ID] && len(es) > 0 {
			aside = append(aside, n.ID)
		}
	}
	isAside := map[string]bool{}
	for _, id := range aside {
		isAside[id] = true
	}
	for _, n := range nodes {
		switch {
		case n.Database:
			level[n.ID] = bottom
		case !linked[n.ID]:
			level[n.ID] = 0
		}
	}
	// Levels without a card (when no app sits right above the databases) close up.
	used := map[int]bool{}
	for _, n := range nodes {
		if !isAside[n.ID] {
			used[level[n.ID]] = true
		}
	}
	remap, next := map[int]int{}, 0
	for l := 0; l <= bottom; l++ {
		if used[l] {
			remap[l] = next
			next++
		}
	}
	levels := make([][]string, next)
	for _, n := range sorted {
		if isAside[n.ID] {
			continue
		}
		l := remap[level[n.ID]]
		level[n.ID] = l
		levels[l] = append(levels[l], n.ID)
	}

	// 3. Order within levels by the neighbours' average position, sweeping down and up.
	neighbours := map[string][]string{}
	for _, e := range es {
		neighbours[e.from] = append(neighbours[e.from], e.to)
		neighbours[e.to] = append(neighbours[e.to], e.from)
	}
	pos := map[string]float64{} // 0..1 across its level
	place := func(l int) {
		for i, id := range levels[l] {
			if len(levels[l]) == 1 {
				pos[id] = 0.5
			} else {
				pos[id] = float64(i) / float64(len(levels[l])-1)
			}
		}
	}
	for l := range levels {
		place(l)
	}
	sweep := func(l int, above bool) {
		bary := map[string]float64{}
		for _, id := range levels[l] {
			sum, k := 0.0, 0
			for _, nb := range neighbours[id] {
				if (above && level[nb] < l) || (!above && level[nb] > l) {
					sum += pos[nb]
					k++
				}
			}
			if k == 0 {
				bary[id] = pos[id] // nothing on that side: where it is
			} else {
				bary[id] = sum / float64(k)
			}
		}
		slices.SortStableFunc(levels[l], func(a, b string) int { return cmp.Compare(bary[a], bary[b]) })
		place(l)
	}
	for range 6 {
		for l := 1; l < len(levels); l++ {
			sweep(l, true)
		}
		for l := len(levels) - 2; l >= 0; l-- {
			sweep(l, false)
		}
	}

	// 4. Lines of at most layoutMaxRow cards, centred under the widest.
	var lines [][]string
	for _, lv := range levels {
		for len(lv) > layoutMaxRow {
			lines = append(lines, lv[:layoutMaxRow])
			lv = lv[layoutMaxRow:]
		}
		if len(lv) > 0 {
			lines = append(lines, lv)
		}
	}
	widest := 0
	for _, ln := range lines {
		widest = max(widest, len(ln))
	}
	out := map[string][2]float64{}
	for r, ln := range lines {
		offset := float64(widest-len(ln)) * layoutColumn / 2
		for i, id := range ln {
			out[id] = [2]float64{offset + float64(i)*layoutColumn, float64(r) * layoutRow}
		}
	}
	// The unconnected apps: one column to the right, a little apart, from the top down.
	for i, id := range aside {
		out[id] = [2]float64{float64(widest)*layoutColumn + layoutColumn/3, float64(i) * layoutRow}
	}
	return out
}

// greedyOrder is Eades, Lin and Smyth's order for a small feedback arc set: services nobody uses
// first, services that use nothing last, and in a cycle the one the services already placed lead to
// most, then the one that uses the most and is used the least. Ties go by the order of nodes.
func greedyOrder(nodes []layoutNode, edges func(yield func(from, to string))) []string {
	out, in := map[string]map[string]bool{}, map[string]map[string]bool{}
	for _, n := range nodes {
		out[n.ID], in[n.ID] = map[string]bool{}, map[string]bool{}
	}
	var all [][2]string
	edges(func(from, to string) {
		out[from][to] = true
		in[to][from] = true
		all = append(all, [2]string{from, to})
	})
	left := slices.Clone(nodes)
	remove := func(id string) {
		left = slices.DeleteFunc(left, func(n layoutNode) bool { return n.ID == id })
		for o := range out[id] {
			delete(in[o], id)
		}
		for i := range in[id] {
			delete(out[i], id)
		}
	}
	var head, tail []string
	inHead := map[string]bool{}
	// fromAbove counts the users of id already placed at the front: in a cycle, the service the
	// cards above lead to comes next, so the picture follows how requests flow in.
	fromAbove := func(id string) int {
		n := 0
		for _, e := range all {
			if e[1] == id && inHead[e[0]] {
				n++
			}
		}
		return n
	}
	for len(left) > 0 {
		progress := true
		for progress {
			progress = false
			for _, n := range left {
				if len(out[n.ID]) == 0 { // uses nothing left: to the end
					tail = append(tail, n.ID)
					remove(n.ID)
					progress = true
					break
				}
			}
			for _, n := range left {
				if len(in[n.ID]) == 0 { // used by nothing left: to the front
					head = append(head, n.ID)
					inHead[n.ID] = true
					remove(n.ID)
					progress = true
					break
				}
			}
		}
		if len(left) == 0 {
			break
		}
		best := left[0]
		score := func(n layoutNode) [2]int { return [2]int{fromAbove(n.ID), len(out[n.ID]) - len(in[n.ID])} }
		for _, n := range left[1:] {
			if a, b := score(n), score(best); a[0] > b[0] || (a[0] == b[0] && a[1] > b[1]) {
				best = n
			}
		}
		head = append(head, best.ID)
		inHead[best.ID] = true
		remove(best.ID)
	}
	slices.Reverse(tail)
	return append(head, tail...)
}
