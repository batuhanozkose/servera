package server

import (
	"slices"
	"sort"
)

// layoutNode is one card for layeredLayout.
type layoutNode struct {
	ID       string
	Name     string
	Database bool
}

const (
	layoutColumn = 360.0
	layoutRow    = 260.0
)

// layeredLayout arranges cards so connections read top to bottom: a service sits below every
// service that uses it, so apps come first and the databases they share at the bottom. Within a
// row, cards follow the order of what they connect to, which keeps lines short and uncrossed.
// edges are [user, used] pairs. Returns the top-left corner of each card.
func layeredLayout(nodes []layoutNode, edges [][2]string) map[string][2]float64 {
	users := map[string][]string{} // used → users
	uses := map[string][]string{}  // user → used
	for _, e := range edges {
		users[e[1]] = append(users[e[1]], e[0])
		uses[e[0]] = append(uses[e[0]], e[1])
	}
	// Row: the longest chain of users above a card. Bounded passes keep cycles finite.
	row := map[string]int{}
	for range nodes {
		changed := false
		for _, e := range edges {
			if r := row[e[0]] + 1; r > row[e[1]] && r < len(nodes) {
				row[e[1]], changed = r, true
			}
		}
		if !changed {
			break
		}
	}
	last := 0
	for _, n := range nodes {
		last = max(last, row[n.ID])
	}
	// A database nobody uses still belongs with the data, on the bottom row.
	for _, n := range nodes {
		if n.Database && len(users[n.ID]) == 0 && last > 0 {
			row[n.ID] = last
		}
	}

	rows := make([][]layoutNode, last+1)
	for _, n := range nodes {
		rows[row[n.ID]] = append(rows[row[n.ID]], n)
	}
	sort.SliceStable(rows[0], func(i, j int) bool {
		a, b := rows[0][i], rows[0][j]
		if a.Database != b.Database {
			return !a.Database
		}
		return a.Name < b.Name
	})
	pos := map[string]float64{} // index within its row
	for i, n := range rows[0] {
		pos[n.ID] = float64(i)
	}
	for r := 1; r <= last; r++ {
		center := func(n layoutNode) float64 {
			sum, k := 0.0, 0
			for _, u := range users[n.ID] {
				if row[u] < r {
					sum += pos[u]
					k++
				}
			}
			if k == 0 {
				return 1e9 // nothing above: to the right
			}
			return sum / float64(k)
		}
		slices.SortStableFunc(rows[r], func(a, b layoutNode) int {
			ca, cb := center(a), center(b)
			switch {
			case ca < cb:
				return -1
			case ca > cb:
				return 1
			}
			if a.Name < b.Name {
				return -1
			}
			return 1
		})
		for i, n := range rows[r] {
			pos[n.ID] = float64(i)
		}
	}

	widest := 0
	for _, r := range rows {
		widest = max(widest, len(r))
	}
	out := map[string][2]float64{}
	for r, cards := range rows {
		offset := float64(widest-len(cards)) * layoutColumn / 2 // centre each row under the widest
		for i, n := range cards {
			out[n.ID] = [2]float64{offset + float64(i)*layoutColumn, float64(r) * layoutRow}
		}
	}
	return out
}
