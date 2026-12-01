package main

// WoW can't load a SavedVariables file with more than 262143 distinct constants (the strings and numbers of its
// table keys and values, each counted once; list items have no key): "constant table overflow", AHDB then starts
// empty and its next saves replace AuctionDB.lua and AuctionDB.lua.bak. The addon keeps its file under budget (its
// Size.lua), but the merged history can push it over: each file written here is kept under budget too, by leaving
// out the price history of the items last seen the longest ago, suffix variants first, like the addon.

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	constantLimit = 262143
	budget        = 250000 // BUDGET of Size.lua
)

// constants is a set of Lua constants: "s" + string, "n" + number.
type constants map[string]struct{}

func (c constants) str(s string) { c["s"+s] = struct{}{} }

func (c constants) num(v int64) { c["n"+strconv.FormatInt(v, 10)] = struct{}{} }

func (c constants) add(v any) {
	switch v := v.(type) {
	case string:
		c.str(v)
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1<<53 {
			c.num(int64(v))
		} else {
			c["n"+strconv.FormatFloat(v, 'g', -1, 64)] = struct{}{}
		}
	}
}

// walk adds the constants of t, except the value of its entry skip (nil: none).
func (c constants) walk(t *Table, skip *Entry) {
	for i := range t.Entries {
		e := &t.Entries[i]
		if e.Key != nil {
			c.add(e.Key)
		}
		if e == skip {
			continue
		}
		if st, ok := e.Val.(*Table); ok {
			c.walk(st, nil)
		} else {
			c.add(e.Val)
		}
	}
}

// addHouses adds the constants of the houses table as Lua writes it.
func (c constants) addHouses(hs Houses) {
	for name, h := range hs {
		c.str(name)
		c.str("items")
		c.str("daily")
		c.str("scans")
		for _, m := range []map[string][]Point{h.Items, h.Daily} {
			for key, list := range m {
				if len(list) == 0 {
					continue
				}
				if strings.Contains(key, ":") {
					c.str(key)
				} else {
					c.num(keyID(key))
				}
				c.str(joinPoints(list))
			}
		}
		for _, s := range h.Scans {
			for _, v := range s {
				c.num(v)
			}
		}
	}
}

// countWith is the number of constants of the file with hs as its houses, rest being the constants of the rest of the
// file.
func countWith(rest constants, hs Houses) int {
	c := constants{}
	c.addHouses(hs)
	n := len(rest)
	for k := range c {
		if _, ok := rest[k]; !ok {
			n++
		}
	}
	return n
}

func (hs Houses) clone() Houses {
	out := Houses{}
	for name, h := range hs {
		out[name] = &House{Items: maps.Clone(h.Items), Daily: maps.Clone(h.Daily), Scans: h.Scans}
	}
	return out
}

// lastSeen is the ts of the last point of list, 0 if none.
func lastSeen(list []Point) int64 {
	if len(list) == 0 || len(list[len(list)-1]) == 0 {
		return 0
	}
	return list[len(list)-1][0]
}

// fit returns hs, or when the file would be over budget with it, a copy without the history of the items last seen
// the longest ago (suffix variants first) that brings it under budget; also the constants before and the number of
// item histories left out.
func fit(rest constants, hs Houses) (Houses, int, int) {
	total := countWith(rest, hs)
	if total <= budget {
		return hs, total, 0
	}
	before := total
	type entry struct {
		h       *House
		key     string
		variant bool
		ts      int64
	}
	var list []entry
	refs := map[string]int{} // houses per key
	for _, h := range hs {
		keys := map[string]bool{}
		for _, m := range []map[string][]Point{h.Items, h.Daily} {
			for k := range m {
				keys[k] = true
			}
		}
		for k := range keys {
			list = append(list, entry{h, k, strings.Contains(k, ":"), max(lastSeen(h.Items[k]), lastSeen(h.Daily[k]))})
			refs[k]++
		}
	}
	slices.SortFunc(list, func(a, b entry) int {
		if a.variant != b.variant {
			if a.variant {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.ts, b.ts)
	})
	out := hs.clone()
	// the same *House in out, by the original
	same := map[*House]*House{}
	for name, h := range hs {
		same[h] = out[name]
	}
	dropped := 0
	for i := 0; i < len(list) && total > budget; {
		// the estimate can be low (constants shared with other values), so counted again after each round
		for ; i < len(list) && total > budget; i++ {
			e := list[i]
			h := same[e.h]
			for _, m := range []map[string][]Point{h.Items, h.Daily} {
				if len(m[e.key]) > 0 {
					total-- // its value
				}
				delete(m, e.key)
			}
			dropped++
			refs[e.key]--
			if refs[e.key] == 0 {
				total-- // its key
			}
		}
		total = countWith(rest, out)
	}
	return out, before, dropped
}
