package main

// AHDB price history (AuctionDB History.lua), per auction house:
// - items[itemID] = recent scans "ts,min,median,qty ts,min,median,qty ..." oldest first
// - daily[itemID] = one entry per older day "ts,min,median,qty,scans ..." oldest first (ts of the day's last scan)
// - scans = list of {ts, entries, items}
// Random suffix gear on WoW Forever also has each suffix under "itemID:bonusIDs" (string key, e.g. "6604:12721"),
// kept and merged like the items. Keys here are the Lua keys as text: "2589" (number key), "6604:12721".
// Merged like the addon does with prices from trusted characters: same scan (ts) kept once, same day combined (lowest
// min, median of the entry with more scans, scan weighted quantity, scans added; but an entry that is the other one
// plus later scans replaces it, not to count scans twice), then compacted like the addon does
// (scans of days before the house's last 30 scans or the last 7 days rolled into daily entries, those older than 180
// days dropped). The history from before the WoW Forever launch is dropped. Auction houses are merged by name, which
// on WoW Forever includes the region and ruleset (see Houses).

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	day         = 86400
	maxScans    = 100
	recentScans = 30 // RECENT_SCANS, RECENT_DAYS and DAILY_DAYS of History.lua
	recentDays  = 7
	dailyDays   = 180
)

// foreverLaunch: WoW Forever launched 2026-11-04, the stress test (same _forever_ folder) ended before 2026-11-01 00:00
// UTC (a day start, LAUNCH of History.lua).
const foreverLaunch = 1793491200

// launch: the history from before is dropped at each Compact, so it doesn't come back from files or computers not
// cleaned yet. foreverLaunch for a _forever_ folder, else 0 (nothing dropped).
var launch int64

// sinceLaunch is list without the points from before launch.
func sinceLaunch(list []Point) []Point {
	return slices.DeleteFunc(slices.Clone(list), func(p Point) bool { return len(p) > 0 && p[0] < launch })
}

// Point is a recent scan {ts, min, median, qty} or a daily entry {ts, min, median, qty, scans}.
type Point []int64

// House is the price history of one auction house, by item key (see itemKey).
type House struct {
	Items map[string][]Point
	Daily map[string][]Point
	Scans []Point
}

// itemKey matches the history keys: an itemID, or an itemID and the bonus IDs of a random suffix.
var itemKey = regexp.MustCompile(`^[0-9]+(:[0-9]+)*$`)

// keyID is the itemID of an item key.
func keyID(key string) int64 {
	id, _, _ := strings.Cut(key, ":")
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}

// Houses by name, as AHDB saves them (ADB:HouseKey): "Alliance", "Horde", "Neutral", on WoW Forever after the region
// and ruleset, whose auction houses are separate: "na-forever-rp Alliance", "eu-forever-pve Neutral"...
type Houses map[string]*House

// forever: a _forever_ folder, where the houses without region and ruleset are history from before AHDB saved it
// per ruleset (up to v2.6.1), all rulesets mixed.
var forever bool

// splitLegacy returns hs without the houses from before the rulesets, and those: they aren't merged or sent anywhere
// (so they can't come back in accounts that already moved theirs), AHDB moves them to a ruleset at the account's next
// login.
func splitLegacy(hs Houses) (Houses, Houses) {
	if !forever || hs == nil {
		return hs, nil
	}
	tagged, legacy := Houses{}, Houses{}
	for name, h := range hs {
		if strings.Contains(name, " ") {
			tagged[name] = h
		} else {
			legacy[name] = h
		}
	}
	return tagged, legacy
}

// with returns hs plus the houses of other.
func (hs Houses) with(other Houses) Houses {
	if len(other) == 0 {
		return hs
	}
	out := maps.Clone(hs)
	maps.Copy(out, other)
	return out
}

func newHouse() *House {
	return &House{Items: map[string][]Point{}, Daily: map[string][]Point{}}
}

func parsePoints(s string) ([]Point, error) {
	var list []Point
	for ps := range strings.FieldsSeq(s) {
		var p Point
		for f := range strings.SplitSeq(ps, ",") {
			v, err := strconv.ParseInt(f, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("bad point %q", ps)
			}
			p = append(p, v)
		}
		list = append(list, p)
	}
	return list, nil
}

func numbers(t *Table) Point {
	var p Point
	for _, e := range t.Entries {
		if v, ok := e.Val.(float64); ok {
			p = append(p, int64(math.Round(v)))
		}
	}
	return p
}

// points reads a history value: the current string format, or a list of {ts, min, median, qty} tables (AHDB 2.0.x).
func points(v any) ([]Point, error) {
	switch v := v.(type) {
	case string:
		return parsePoints(v)
	case *Table:
		var list []Point
		for _, e := range v.Entries {
			if t, ok := e.Val.(*Table); ok {
				list = append(list, numbers(t))
			}
		}
		return list, nil
	}
	return nil, fmt.Errorf("unexpected history value %v", v)
}

func readItems(t *Table, into map[string][]Point) error {
	for _, e := range t.Entries {
		var key string
		switch k := e.Key.(type) {
		case float64:
			key = strconv.FormatInt(int64(k), 10)
		case string:
			if !strings.Contains(k, ":") || !itemKey.MatchString(k) {
				continue
			}
			key = k
		default:
			continue
		}
		list, err := points(e.Val)
		if err != nil {
			return fmt.Errorf("item %v: %w", key, err)
		}
		if len(list) > 0 {
			into[key] = list
		}
	}
	return nil
}

// ReadHouses converts the saved "houses" table.
func ReadHouses(t *Table) (Houses, error) {
	hs := Houses{}
	for _, e := range t.Entries {
		name, ok1 := e.Key.(string)
		ht, ok2 := e.Val.(*Table)
		if !ok1 || !ok2 {
			continue
		}
		h := newHouse()
		if it := ht.Get("items"); it != nil {
			if tt, ok := it.Val.(*Table); ok {
				if err := readItems(tt, h.Items); err != nil {
					return nil, fmt.Errorf("%s items: %w", name, err)
				}
			}
		}
		if d := ht.Get("daily"); d != nil {
			if tt, ok := d.Val.(*Table); ok {
				if err := readItems(tt, h.Daily); err != nil {
					return nil, fmt.Errorf("%s daily: %w", name, err)
				}
			}
		}
		if s := ht.Get("scans"); s != nil {
			if tt, ok := s.Val.(*Table); ok {
				for _, se := range tt.Entries {
					if st, ok := se.Val.(*Table); ok {
						h.Scans = append(h.Scans, numbers(st))
					}
				}
			}
		}
		hs[name] = h
	}
	return hs, nil
}

func sortByTS(list []Point) {
	sort.SliceStable(list, func(i, j int) bool { return list[i][0] < list[j][0] })
}

// mergeTS is the union by ts (first field), sorted.
func mergeTS(a, b []Point) []Point {
	seen := map[int64]bool{}
	var out []Point
	for _, list := range [][]Point{a, b} {
		for _, p := range list {
			if len(p) == 0 || seen[p[0]] {
				continue
			}
			seen[p[0]] = true
			out = append(out, p)
		}
	}
	sortByTS(out)
	return out
}

func lowest(a, b int64) int64 {
	if a == 0 || (b > 0 && b < a) {
		return b
	}
	return a
}

// includes returns whether the daily entry q can be p combined with later scans: later last scan, more scans, min as
// low. Then it's taken as such (an older copy of the same day merged again, e.g. from a file written before the last
// sync), instead of counting p's scans twice.
func includes(q, p Point) bool {
	return q[0] > p[0] && q[4] > p[4] && lowest(q[1], p[1]) == q[1]
}

// MergeDaily merges daily entries by day, same rules as the addon's mergeDaily (History.lua), except an entry that
// includes the other one (see includes) is kept as is.
func MergeDaily(a, b []Point) []Point {
	byDay := map[int64]Point{}
	var days []int64
	for _, list := range [][]Point{a, b} {
		for _, p := range list {
			if len(p) < 5 {
				continue
			}
			d := p[0] / day
			q, ok := byDay[d]
			if !ok {
				byDay[d] = p
				days = append(days, d)
				continue
			}
			switch {
			case q[0] == p[0] || includes(q, p): // same last scan: same data
				continue
			case includes(p, q):
				byDay[d] = p
				continue
			}
			n := q[4] + p[4]
			med := p[2]
			if q[4] >= p[4] {
				med = q[2]
			}
			if med == 0 {
				med = max(q[2], p[2])
			}
			qty := ((q[3]*q[4]+p[3]*p[4])*2 + n) / (2 * n) // rounded like math.floor(x / n + 0.5)
			byDay[d] = Point{max(q[0], p[0]), lowest(q[1], p[1]), med, qty, n}
		}
	}
	slices.Sort(days)
	out := make([]Point, 0, len(days))
	for _, d := range days {
		out = append(out, byDay[d])
	}
	return out
}

// median is the lower median of the non-zero values, 0 if none (the addon's ADB:Median).
func median(values []int64) int64 {
	var v []int64
	for _, x := range values {
		if x > 0 {
			v = append(v, x)
		}
	}
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[(len(v)+1)/2-1]
}

// rollup makes one {ts, min, median, qty, scans} per day of the scan points (sorted), like the addon's rollup.
func rollup(points []Point) []Point {
	var days []Point
	for i := 0; i < len(points); {
		d := points[i][0] / day
		var minU, qty, n, ts int64
		var meds []int64
		for ; i < len(points) && points[i][0]/day == d; i++ {
			p := points[i]
			minU = lowest(minU, p[1])
			meds = append(meds, p[2])
			qty += p[3]
			n++
			ts = p[0]
		}
		days = append(days, Point{ts, minU, median(meds), (2*qty + n) / (2 * n), n})
	}
	return days
}

// recentDay is the first day kept as single scans: the days of the house's last recentScans scans, at most recentDays
// days (today included), like the addon's recentDay.
func (h *House) recentDay(now int64) int64 {
	first := max(now/day-recentDays+1, launch/day)
	if n := len(h.Scans); n >= recentScans && len(h.Scans[n-recentScans]) > 0 {
		first = max(first, h.Scans[n-recentScans][0]/day)
	}
	return first
}

// Compact rolls the scans of the days before the recent ones into daily entries and drops the daily entries older
// than dailyDays, like the addon does at each scan (CompactHistory), so merged history doesn't bring back what the
// addon already rolled up. The history from before launch is dropped (launch is a day start: older scans are rolled
// into daily entries of the days before it, then dropped with them).
func (h *House) Compact(now int64) {
	h.Scans = sinceLaunch(h.Scans)
	cutoff := h.recentDay(now)
	oldest := max(now-dailyDays*day, launch)
	for id, list := range h.Items {
		var keep, old []Point
		for _, p := range list {
			switch {
			case len(p) < 4:
			case p[0]/day < cutoff:
				old = append(old, p)
			default:
				keep = append(keep, p)
			}
		}
		if len(keep) == len(list) {
			continue
		}
		h.Daily[id] = MergeDaily(h.Daily[id], rollup(old))
		h.Items[id] = keep
		if len(keep) == 0 {
			delete(h.Items, id)
		}
	}
	for id, list := range h.Daily {
		keep := slices.DeleteFunc(slices.Clone(list), func(p Point) bool { return p[0] < oldest })
		switch {
		case len(keep) == 0:
			delete(h.Daily, id)
		case len(keep) < len(list):
			h.Daily[id] = keep
		}
	}
}

// Compact compacts every house.
func (hs Houses) Compact(now int64) {
	for _, h := range hs {
		h.Compact(now)
	}
}

// PreLaunch counts the recent scan prices, daily entries and scans from before launch.
func (hs Houses) PreLaunch() int {
	n := 0
	count := func(list []Point) {
		n += len(list) - len(sinceLaunch(list))
	}
	for _, h := range hs {
		for _, l := range h.Items {
			count(l)
		}
		for _, l := range h.Daily {
			count(l)
		}
		count(h.Scans)
	}
	return n
}

// Merge adds the history of other into h.
func (h *House) Merge(other *House) {
	for id, list := range other.Items {
		h.Items[id] = mergeTS(h.Items[id], list)
	}
	for id, list := range other.Daily {
		h.Daily[id] = MergeDaily(h.Daily[id], list)
	}
	h.Scans = mergeTS(h.Scans, other.Scans)
	if len(h.Scans) > maxScans {
		h.Scans = h.Scans[len(h.Scans)-maxScans:]
	}
}

// dropList: the auction houses (full names, or a region and ruleset for all its houses) whose history is removed and
// never merged again (-drop).
var dropList []string

// isDropped returns whether the auction house name is in dropList.
func isDropped(name string) bool {
	for _, d := range dropList {
		if name == d || strings.HasPrefix(name, d+" ") {
			return true
		}
	}
	return false
}

// withoutDropped removes the dropped houses from hs, returns their names.
func (hs Houses) withoutDropped() []string {
	var names []string
	for name := range hs {
		if isDropped(name) {
			delete(hs, name)
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Merge adds the history of other into hs (except the dropped houses).
func (hs Houses) Merge(other Houses) {
	for name, oh := range other {
		if isDropped(name) {
			continue
		}
		h := hs[name]
		if h == nil {
			h = newHouse()
			hs[name] = h
		}
		h.Merge(oh)
	}
}

// Counts returns items (itemIDs, suffixes not counted), recent points, daily entries, scans.
func (h *House) Counts() (items, recent, daily, scans int) {
	ids := map[int64]bool{}
	for key, l := range h.Items {
		ids[keyID(key)] = true
		recent += len(l)
	}
	for key, l := range h.Daily {
		ids[keyID(key)] = true
		daily += len(l)
	}
	return len(ids), recent, daily, len(h.Scans)
}

// newScans counts the scans of merged that old doesn't have (by ts): the scans list only keeps the last maxScans, so
// its length doesn't grow anymore once full.
func newScans(old, merged *House) int {
	seen := map[int64]bool{}
	if old != nil {
		for _, s := range old.Scans {
			if len(s) > 0 {
				seen[s[0]] = true
			}
		}
	}
	n := 0
	for _, s := range merged.Scans {
		if len(s) > 0 && !seen[s[0]] {
			n++
		}
	}
	return n
}

// Added describes what merged (compacted at now) has more than hs, per auction house, e.g. "Horde AH: +3 items, +40
// recent scan prices, +2 daily, +1 scans"; "" if it's only hs compacted. hs is compared compacted at now too, so the
// scans rolled into daily entries since it was last compacted don't count as removed scans and added days.
func (hs Houses) Added(merged Houses, now int64) string {
	base := Houses{}
	base.Merge(hs)
	base.Compact(now)
	if base.Lua("\n") == merged.Lua("\n") {
		return ""
	}
	hs = base
	var parts []string
	names := make([]string, 0, len(merged))
	for n := range merged {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		var items, recent, daily int
		h := hs[n]
		if h != nil {
			items, recent, daily, _ = h.Counts()
		}
		mi, mr, md, _ := merged[n].Counts()
		scans := newScans(h, merged[n])
		if mi == items && mr == recent && md == daily && scans == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s AH: %+d items, %+d recent scan prices, %+d daily, %+d scans", n,
			mi-items, mr-recent, md-daily, scans))
	}
	if len(parts) == 0 {
		return "same days combined"
	}
	return strings.Join(parts, "; ")
}

func joinPoints(list []Point) string {
	parts := make([]string, len(list))
	for i, p := range list {
		f := make([]string, len(p))
		for j, v := range p {
			f[j] = strconv.FormatInt(v, 10)
		}
		parts[i] = strings.Join(f, ",")
	}
	return strings.Join(parts, " ")
}

// sortedKeys: by itemID, the item before its suffixes.
func sortedKeys(m map[string][]Point) []string {
	keys := slices.Collect(maps.Keys(m))
	slices.SortFunc(keys, func(a, b string) int {
		if c := cmp.Compare(keyID(a), keyID(b)); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	return keys
}

// luaKey is the key as written in the saved variables: [2589], ["6604:12721"].
func luaKey(key string) string {
	if strings.Contains(key, ":") {
		return strconv.Quote(key)
	}
	return key
}

// Lua writes the houses table (the value of ["houses"] in the saved variables), nl as line ending.
func (hs Houses) Lua(nl string) string {
	var sb strings.Builder
	w := func(indent int, s string) {
		sb.WriteString(strings.Repeat("\t", indent))
		sb.WriteString(s)
		sb.WriteString(nl)
	}
	sb.WriteString("{" + nl)
	names := make([]string, 0, len(hs))
	for n := range hs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		h := hs[n]
		w(2, fmt.Sprintf("[%q] = {", n))
		for _, part := range []struct {
			key string
			m   map[string][]Point
		}{{"items", h.Items}, {"daily", h.Daily}} {
			w(3, fmt.Sprintf("[%q] = {", part.key))
			for _, key := range sortedKeys(part.m) {
				if len(part.m[key]) > 0 {
					w(4, fmt.Sprintf("[%s] = %q,", luaKey(key), joinPoints(part.m[key])))
				}
			}
			w(3, "},")
		}
		w(3, `["scans"] = {`)
		for _, s := range h.Scans {
			f := make([]string, len(s))
			for j, v := range s {
				f[j] = strconv.FormatInt(v, 10)
			}
			w(4, "{"+strings.Join(f, ", ")+"},")
		}
		w(3, "},")
		w(2, "},")
	}
	sb.WriteString("\t}")
	return sb.String()
}
