package main

import "agentkey/internal/attention"

type sessionGroupRow struct {
	attention.Session
	depth, children int
}

func visibleSessionRows(rows []attention.Session, expanded map[[3]string]bool) []sessionGroupRow {
	byKey := make(map[[3]string]attention.Session, len(rows))
	children := make(map[[3]string][]attention.Session)
	for _, row := range rows {
		byKey[row.Key()] = row
	}
	var roots []attention.Session
	for _, row := range rows {
		parent, ok := byKey[row.ParentKey()]
		// Reject cycles, including bad metadata received from custom adapters.
		seen := map[[3]string]bool{row.Key(): true}
		for ancestor, found := parent, ok; found; ancestor, found = byKey[ancestor.ParentKey()] {
			if seen[ancestor.Key()] {
				ok = false
				break
			}
			seen[ancestor.Key()] = true
		}
		if ok {
			children[parent.Key()] = append(children[parent.Key()], row)
		} else {
			roots = append(roots, row)
		}
	}
	var visible []sessionGroupRow
	var walk func(attention.Session, int)
	walk = func(row attention.Session, depth int) {
		nested := children[row.Key()]
		visible = append(visible, sessionGroupRow{row, depth, len(nested)})
		if expanded[row.Key()] {
			for _, child := range nested {
				walk(child, depth+1)
			}
		}
	}
	for _, row := range roots {
		walk(row, 0)
	}
	return visible
}
